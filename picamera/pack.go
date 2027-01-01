package picamera

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts/codecs"
)

const (
	clockRate  = 90000
	clockStart = clockRate
	frameSpace = 64 << 10
)

var errReaderLeft = errors.New("nobody watches the video any more")

func pack(to io.Writer, video, times *os.File) error {
	from, err := newFrames(video, times)
	if err != nil {
		return err
	}
	out := bufio.NewWriterSize(to, frameSpace)
	track := &mpegts.Track{Codec: &codecs.H264{}}
	ts := &mpegts.Writer{W: out, Tracks: []*mpegts.Track{track}}
	if err := ts.Initialize(); err != nil {
		return err
	}
	return from.each(func(at time.Duration, frame []byte) error {
		var units h264.AnnexB
		if err := units.Unmarshal(frame); err != nil {
			return fmt.Errorf("the camera gave a broken picture: %w", err)
		}
		clock := clockStart + int64(at*clockRate/time.Second)
		if err := errors.Join(ts.WriteH264(track, clock, clock, units), out.Flush()); err != nil {
			return errors.Join(errReaderLeft, err)
		}
		return nil
	})
}
