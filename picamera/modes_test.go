package picamera

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	listedOnZero2 = `Available cameras
-----------------
0 : ov5647 [2592x1944 10-bit GBRG] (/base/soc/i2c0mux/i2c@1/ov5647@36)
    Modes: 'SGBRG10_CSI2P' : 640x480 [62.50 fps - (16, 0)/2560x1920 crop]
                             1296x972 [46.34 fps - (0, 0)/2592x1944 crop]
                             1920x1080 [32.81 fps - (348, 434)/1928x1080 crop]
                             2592x1944 [15.63 fps - (0, 0)/2592x1944 crop]

`
	twoFormats = `0 : imx219 [3280x2464 10-bit RGGB] (/base/soc/i2c0mux/i2c@1/imx219@10)
    Modes: 'SRGGB10_CSI2P' : 1640x1232 [41.85 fps - (0, 0)/3280x2464 crop]
                             1920x1080 [47.57 fps - (680, 692)/1920x1080 crop]
           'SRGGB8' : 1640x1232 [83.70 fps - (0, 0)/3280x2464 crop]
`
)

func modeOf(t *testing.T, listing, resolution, rate string) string {
	t.Helper()
	found := parseCameras(listing)
	require.Len(t, found, 1)
	s := usual()
	s.Resolution, s.FrameRate = resolution, rate
	_, mode, _ := strings.Cut(strings.Join(s.command(found[0]), " "), "--mode ")
	mode, _, _ = strings.Cut(mode, " ")
	return mode
}

func TestTheFastestSensorModeThatShowsTheWholePictureIsUsed(t *testing.T) {
	for _, tc := range []struct{ why, listing, resolution, rate, mode string }{
		{"faster than full HD and wider", listedOnZero2, "1280x720", "30", "1296:972:10:P"},
		{"slow enough for every mode", listedOnZero2, "1280x720", "15", "1296:972:10:P"},
		{"only one is large enough", listedOnZero2, "1920x1080", "30", "1920:1080:10:P"},
		{"none is both large and fast enough", listedOnZero2, "1280x720", "60", ""},
		{"the fastest would cut the edges off", twoFormats, "1280x720", "30", ""},
		{"a camera that lists no modes", "0 : imx708 [4608x2592 10-bit RGGB] (/base)\n", "1280x720", "30", ""},
	} {
		t.Run(tc.why, func(t *testing.T) {
			require.Equal(t, tc.mode, modeOf(t, tc.listing, tc.resolution, tc.rate))
		})
	}
}

func TestOnlyPackedFormatsAreOffered(t *testing.T) {
	require.Len(t, parseModes(twoFormats), 2)
}
