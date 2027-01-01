package picamera

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	streamHeader = "HTTP/1.1 200 OK\r\nContent-Type: video/mp2t\r\nConnection: close\r\n\r\n"
	settled      = 2 * time.Second
	exitWithin   = time.Second
	keptOutput   = 4 << 10
)

var errNotLocal = errors.New("the video goes only to Aircast on this device")

type player struct {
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
	defer func() { _ = conn.Close() }()
	local, ok := conn.(*net.UnixConn)
	if !ok {
		return errNotLocal
	}
	if _, err = io.WriteString(local, streamHeader); err != nil {
		return err
	}
	out, err := local.File()
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	running, kill := context.WithCancel(context.Background())
	said := &tail{}
	cmd := exec.CommandContext(running, program, argv[1:]...) //nolint:gosec // G204: rpicam-vid with the owner's checked settings
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = out, said, exitWithin
	if err := syscall.SetNonblock(int(out.Fd()), false); err != nil {
		kill()
		return err
	}
	if err := cmd.Start(); err != nil {
		kill()
		p.fail(err.Error())
		return err
	}
	started := &process{kill: kill, done: make(chan struct{}), started: time.Now()}
	p.mu.Lock()
	p.current = started
	p.mu.Unlock()
	go func() {
		defer close(started.done)
		defer kill()
		err := cmd.Wait()
		p.ended(started, running.Err() != nil, err, said.lastLine())
	}()
	return nil
}

func (p *player) ended(which *process, asked bool, err error, said string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == which {
		p.current = nil
	}
	if asked || err == nil || readerLeft(err) {
		p.failure = ""
		return
	}
	p.failure = said
	if said == "" {
		p.failure = err.Error()
	}
}

func readerLeft(err error) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return false
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGPIPE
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
		"--codec", "libav", "--libav-format", "mpegts", "--low-latency", "--flush",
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
	return append(args, "--output", "-")
}
