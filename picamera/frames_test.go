package picamera

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	fakeCamera = `pic() { printf '\000\000\000\001\145\210%s' "$1"; echo "$2" >&3; }
`
	parameters = "\x00\x00\x00\x01\x67\x42\x00\x1f\x00\x00\x00\x01\x68\xce\x3c\x80"
)

func slice(kind, first byte, text string) string {
	return "\x00\x00\x00\x01" + string([]byte{kind, first}) + text
}

func pictures(t *testing.T, from io.Reader, most int) (texts []string, clocks []int64) {
	t.Helper()
	reader := &mpegts.Reader{R: from}
	require.NoError(t, reader.Initialize())
	reader.OnDataH264(reader.Tracks()[0], func(pts, _ int64, units [][]byte) error {
		texts, clocks = append(texts, string(units[len(units)-1][2:])), append(clocks, pts)
		return nil
	})
	for len(texts) < most {
		if err := reader.Read(); err != nil {
			require.ErrorIs(t, err, io.EOF)
			return texts, clocks
		}
	}
	return texts, clocks
}

func firstPicture(t *testing.T, from io.Reader) string {
	t.Helper()
	texts, _ := pictures(t, from, 1)
	require.NotEmpty(t, texts)
	return texts[0]
}

func TestAPictureDoesNotWaitForTheNextOne(t *testing.T) {
	r := setUp(t, fakeCamera+`pic only-one 0.000; exec sleep 60`)
	r.Look(t.Context())
	res := r.watch(t)
	got := make(chan bool, 1)
	go func() {
		seen, chunk := []byte{}, make([]byte, 4096)
		for !bytes.Contains(seen, []byte("only-one")) {
			n, err := res.Read(chunk)
			if err != nil {
				got <- false
				return
			}
			seen = append(seen, chunk[:n]...)
		}
		got <- len(seen)%188 == 0
	}()
	select {
	case whole := <-got:
		require.True(t, whole, "the picture ends with a whole packet")
	case <-time.After(patience):
		t.Fatal("the picture is held back")
	}
}

func TestPicturesKeepTheTimeTheyWereTaken(t *testing.T) {
	r := setUp(t, fakeCamera+`echo "# timecode format v2" >&3; pic a 0.000; pic b 33.328; pic c 100.000`)
	r.Look(t.Context())
	texts, clocks := pictures(t, r.watch(t), 3)
	require.Equal(t, []string{"a", "b", "c"}, texts)
	require.Equal(t, []int64{0, 2999, 9000}, []int64{0, clocks[1] - clocks[0], clocks[2] - clocks[0]})
}

func TestPicturesThatComeTogetherAreTakenApart(t *testing.T) {
	video, videoIn, err := os.Pipe()
	require.NoError(t, err)
	times, timesIn, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = video.Close(), times.Close() })
	from, err := newFrames(video, times)
	require.NoError(t, err)

	first := parameters + slice(0x65, 0x88, "a") + slice(0x65, 0x20, "b") + slice(0x65, 0x10, "c")
	second := slice(0x06, 0x05, "about") + slice(0x41, 0x9a, "d") + slice(0x41, 0x20, "e")
	third := slice(0x41, 0x9a, strings.Repeat("f", 300_000))
	wrote := make(chan error, 1)
	go func() {
		_, err := io.WriteString(videoIn, first+second+third[:5000])
		_, _ = io.WriteString(timesIn, "0.000\n33.000\n")
		_, _ = io.WriteString(videoIn, third[5000:])
		_, _ = io.WriteString(timesIn, "66.000\n")
		_, _ = videoIn.Close(), timesIn.Close()
		wrote <- err
	}()
	var got []string
	var at []time.Duration
	require.NoError(t, from.each(func(when time.Duration, frame []byte) error {
		got, at = append(got, string(frame)), append(at, when)
		return nil
	}))
	require.NoError(t, <-wrote)
	require.Equal(t, []string{first, second, third}, got)
	require.Equal(t, []time.Duration{0, 33 * time.Millisecond, 66 * time.Millisecond}, at)
}

func TestThePageSaysWhenThePicturesCannotBeRead(t *testing.T) {
	r := setUp(t, fakeCamera+`pic a soon; exec sleep 60`)
	r.Look(t.Context())
	require.Empty(t, text(t, r.watch(t)))
	assert.Eventually(t, func() bool {
		_, why := r.player(camera{}).state()
		return strings.Contains(why, "without its time")
	}, patience, often)
}
