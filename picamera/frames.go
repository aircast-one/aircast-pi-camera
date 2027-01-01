package picamera

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	readAtOnce  = 64 << 10
	nalTypeMask = 0x1f
	nalSlice    = 1
	nalKeySlice = 5
	firstSlice  = 0x80
)

var startCode = []byte{0, 0, 1}

type frames struct {
	video, times source
}

type source struct {
	fd      int
	waiting []byte
	ended   bool
}

func newFrames(video, times *os.File) (*frames, error) {
	f := &frames{video: source{fd: int(video.Fd())}, times: source{fd: int(times.Fd())}}
	return f, errors.Join(unix.SetNonblock(f.video.fd, true), unix.SetNonblock(f.times.fd, true))
}

func (f *frames) each(do func(at time.Duration, frame []byte) error) error {
	for !f.video.ended || !f.times.ended {
		if err := f.wait(); err != nil {
			return err
		}
		if err := f.times.read(); err != nil {
			return err
		}
		if err := f.video.read(); err != nil {
			return err
		}
		if err := f.pass(do); err != nil {
			return err
		}
	}
	return nil
}

func (f *frames) wait() error {
	fds := make([]unix.PollFd, 0, 2)
	for _, s := range []source{f.video, f.times} {
		if !s.ended {
			fds = append(fds, unix.PollFd{Fd: int32(s.fd), Events: unix.POLLIN}) //nolint:gosec // G115: a file descriptor fits
		}
	}
	if _, err := unix.Poll(fds, -1); err != nil && !errors.Is(err, unix.EINTR) {
		return fmt.Errorf("wait for the camera: %w", err)
	}
	return nil
}

func (s *source) read() error {
	for !s.ended {
		s.waiting = slices.Grow(s.waiting, readAtOnce)
		n, err := unix.Read(s.fd, s.waiting[len(s.waiting):cap(s.waiting)])
		switch {
		case errors.Is(err, unix.EINTR):
		case errors.Is(err, unix.EAGAIN):
			return nil
		case err != nil:
			return fmt.Errorf("read from the camera: %w", err)
		default:
			s.waiting = s.waiting[:len(s.waiting)+n]
			s.ended = n == 0
		}
	}
	return nil
}

func (f *frames) pass(do func(at time.Duration, frame []byte) error) error {
	times, err := f.finished()
	if err != nil || len(times) == 0 {
		return err
	}
	starts := frameStarts(f.video.waiting)
	done := min(len(times), len(starts))
	ends := append(slices.Clone(starts), len(f.video.waiting))
	for i := range done {
		if err := do(times[i], f.video.waiting[starts[i]:ends[i+1]]); err != nil {
			return err
		}
	}
	f.video.waiting = slices.Delete(f.video.waiting, 0, ends[done])
	return nil
}

func (f *frames) finished() ([]time.Duration, error) {
	var times []time.Duration
	for {
		line, rest, whole := bytes.Cut(f.times.waiting, []byte("\n"))
		if !whole {
			return times, nil
		}
		if text := strings.TrimSpace(string(line)); !strings.HasPrefix(text, "#") {
			ms, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, fmt.Errorf("the camera gave a picture without its time: %w", err)
			}
			times = append(times, time.Duration(ms*float64(time.Millisecond)))
		}
		f.times.waiting = slices.Delete(f.times.waiting, 0, len(f.times.waiting)-len(rest))
	}
}

func frameStarts(video []byte) []int {
	var starts []int
	hasPicture := true
	for at := 0; ; {
		next := bytes.Index(video[at:], startCode)
		if next < 0 || at+next+len(startCode)+1 >= len(video) {
			return starts
		}
		begin, header := at+next, at+next+len(startCode)
		at = header
		kind := video[header] & nalTypeMask
		picture := kind == nalSlice || kind == nalKeySlice
		if hasPicture && (!picture || video[header+1]&firstSlice != 0) {
			if begin > 0 && video[begin-1] == 0 {
				begin--
			}
			starts = append(starts, begin)
			hasPicture = false
		}
		hasPicture = hasPicture || picture
	}
}
