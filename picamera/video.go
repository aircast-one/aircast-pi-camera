package picamera

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	streamHeader = "HTTP/1.1 200 OK\r\nContent-Type: video/mp2t\r\nConnection: close\r\n\r\n"
	settled      = 2 * time.Second
	exitWithin   = time.Second
	keptOutput   = 4 << 10
	timesPath    = "/dev/fd/3"
)

type player struct {
	output   string
	starting sync.Mutex

	mu      sync.Mutex
	current *process
	failure string
}

type process struct {
	kill    context.CancelFunc
	done    chan struct{}
	started time.Time
}

func (p *player) play(w http.ResponseWriter, command func() []string) error {
	p.starting.Lock()
	defer p.starting.Unlock()
	argv := command()
	program, err := exec.LookPath(argv[0])
	if err != nil {
		p.fail(err.Error())
		return err
	}
	p.kill()

	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return err
	}
	if _, err = io.WriteString(conn, streamHeader); err != nil {
		return errors.Join(err, conn.Close())
	}
	video, videoIn, err := os.Pipe()
	if err != nil {
		return errors.Join(err, conn.Close())
	}
	times, timesIn, err := os.Pipe()
	if err != nil {
		return errors.Join(err, conn.Close(), video.Close(), videoIn.Close())
	}

	running, cancel := context.WithCancel(context.Background())
	said := &tail{}
	argv = append(argv, "--save-pts", timesPath, "--output", p.output)
	cmd := exec.CommandContext(running, program, argv[1:]...) //nolint:gosec // G204: rpicam-vid with the owner's checked settings
	cmd.Stdout, cmd.ExtraFiles, cmd.Stderr, cmd.WaitDelay = videoIn, []*os.File{timesIn}, said, exitWithin
	err = errors.Join(cmd.Start(), videoIn.Close(), timesIn.Close())
	if err != nil {
		cancel()
		p.fail(err.Error())
		return errors.Join(err, conn.Close(), video.Close(), times.Close())
	}
	kill := func() {
		cancel()
		_ = conn.Close()
	}
	started := &process{kill: kill, done: make(chan struct{}), started: time.Now()}
	p.mu.Lock()
	p.current = started
	p.mu.Unlock()
	go func() {
		defer close(started.done)
		packing := pack(conn, video, times)
		asked := running.Err() != nil || errors.Is(packing, errReaderLeft)
		if packing != nil {
			cancel()
		}
		err := cmd.Wait()
		p.ended(started, asked, packing, err, said.lastLine())
		kill()
		_, _ = video.Close(), times.Close()
	}()
	return nil
}

func (p *player) ended(which *process, asked bool, packing, err error, said string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == which {
		p.current = nil
	}
	switch {
	case asked || packing == nil && err == nil:
		p.failure = ""
	case packing != nil:
		p.failure = packing.Error()
	case said != "":
		p.failure = said
	default:
		p.failure = err.Error()
	}
}

func (p *player) fail(why string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failure = why
}

func (p *player) stop() {
	p.starting.Lock()
	defer p.starting.Unlock()
	p.kill()
}

func (p *player) kill() {
	p.mu.Lock()
	running := p.current
	p.mu.Unlock()
	if running != nil {
		running.kill()
		<-running.done
	}
}

func (p *player) state() (live bool, failure string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current != nil && time.Since(p.current.started) > settled {
		return true, ""
	}
	return false, p.failure
}

type tail struct{ kept []byte }

func (t *tail) Write(b []byte) (int, error) {
	t.kept = append(t.kept, b...)
	t.kept = t.kept[max(0, len(t.kept)-keptOutput):]
	return len(b), nil
}

func (t *tail) lastLine() string {
	lines := strings.Split(strings.TrimSpace(string(t.kept)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func (s Settings) sensorMode(c camera) (sensorMode, bool) {
	wide, high, _ := strings.Cut(s.Resolution, "x")
	width, _ := strconv.Atoi(wide)
	height, _ := strconv.Atoi(high)
	rate, _ := strconv.ParseFloat(s.FrameRate, 64)
	return fastest(c.modes, width, height, rate)
}

func (s Settings) command(c camera) []string {
	width, height, _ := strings.Cut(s.Resolution, "x")
	args := []string{
		program, "--nopreview", "--timeout", "0", "--camera", strconv.Itoa(c.index),
		"--codec", "h264", "--inline", "--low-latency", "--flush",
		"--width", width, "--height", height, "--framerate", s.FrameRate, "--intra", s.FrameRate,
		"--bitrate", s.Bitrate + "kbps",
	}
	if mode, ok := s.sensorMode(c); ok {
		args = append(args, "--mode", mode.String())
	}
	if s.Turn == turnedOver || s.Turn == mirrored {
		args = append(args, "--hflip")
	}
	if s.Turn == turnedOver || s.Turn == mirroredOver {
		args = append(args, "--vflip")
	}
	return args
}
