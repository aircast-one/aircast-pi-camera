package picamera

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aircast-one/aircast-pi-camera/internal/api"
)

const (
	patience = 10 * time.Second
	often    = 10 * time.Millisecond
	listing  = `Available cameras
-----------------
0 : imx708 [4608x2592 10-bit RGGB] (/base/axi/pcie@120000/rp1/i2c@88000/imx708@1a)
    Modes: 'SRGGB10_CSI2P' : 1536x864 [120.13 fps - (768, 432)/3072x1728 crop]
1 : ov5647 [2592x1944 10-bit GBRG] (/base/axi/pcie@120000/rp1/i2c@80000/ov5647@36)
`
)

type fakeAircast struct {
	mu      sync.Mutex
	sources map[string]string
	added   int
}

func (f *fakeAircast) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodGet {
		paths := map[string]map[string]string{}
		for name, source := range f.sources {
			paths[name] = map[string]string{"source": source}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"paths": paths})
		return
	}
	name := strings.Split(r.URL.Path, "/")[4]
	if f.sources[name] != "" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"this name is taken"}`)
		return
	}
	var body struct{ Source string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.sources[name] = body.Source
	f.added++
	_, _ = io.WriteString(w, `{"status":"applied"}`)
}

type rig struct {
	*Service
	aircast *fakeAircast
	client  *http.Client
}

func one(context.Context) ([]camera, error) { return []camera{{model: "imx708"}}, nil }

func setUp(t *testing.T, script string) rig {
	t.Helper()
	fake := &fakeAircast{sources: map[string]string{}}
	web := httptest.NewServer(fake)
	t.Cleanup(web.Close)
	dir, err := os.MkdirTemp("", "csi")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	command := func(s Settings, _ camera) []string { return []string{"sh", "-c", script, "sh", s.Resolution} }
	s, err := New(filepath.Join(dir, "settings.json"), one, aircast{url: web.URL}, command, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	h, err := api.Handler("test", s.Routes())
	require.NoError(t, err)
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	lis, err := (&net.ListenConfig{}).Listen(ctx, "unix", filepath.Join(dir, "s"))
	require.NoError(t, err)
	srv := &http.Server{Handler: h, ReadTimeout: patience}
	go func() { served <- srv.Serve(lis) }()
	t.Cleanup(func() {
		s.Stop()
		_ = srv.Close()
		stop()
		assert.ErrorIs(t, <-served, http.ErrServerClosed)
	})
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "s"))
	}
	return rig{Service: s, aircast: fake, client: &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}}
}

type reply struct {
	io.ReadCloser
	status int
	kind   string
}

func (r rig) call(t *testing.T, method, path string, body any) reply {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), method, "http://csi"+path, bytes.NewReader(raw))
	require.NoError(t, err)
	res, err := r.client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	return reply{ReadCloser: res.Body, status: res.StatusCode, kind: res.Header.Get("Content-Type")}
}

func (r rig) watch(t *testing.T) reply {
	t.Helper()
	return r.call(t, http.MethodGet, "/cameras/csi/video", nil)
}

func requireEnded(t *testing.T, video io.Reader) {
	t.Helper()
	_, err := io.Copy(io.Discard, video)
	require.NoError(t, err)
}

func text(t *testing.T, from io.Reader) string {
	t.Helper()
	raw, err := io.ReadAll(from)
	require.NoError(t, err)
	return string(raw)
}

func TestTheCamerasAreReadFromTheList(t *testing.T) {
	found := parseCameras(listing)
	require.Equal(t, []camera{{index: 0, model: "imx708", modes: []sensorMode{{width: 1536, height: 864, bits: 10, rate: 120.13, seenWidth: 3072, seenHeight: 1728}}}, {index: 1, model: "ov5647"}}, found)
	require.Equal(t, "csi", found[0].name())
	require.Equal(t, "csi-2", found[1].name())
	require.Empty(t, parseCameras("No cameras available!\n"))
}

func TestTheCommandCarriesTheSettings(t *testing.T) {
	require.Equal(t, "rpicam-vid --nopreview --timeout 0 --camera 1 --codec h264 --inline --low-latency --flush "+
		"--width 1280 --height 720 --framerate 30 --intra 30 --bitrate 2000kbps", strings.Join(usual().command(camera{index: 1}), " "))
	for turn, want := range map[string]string{turnedNone: "", turnedOver: "--hflip --vflip", mirrored: "--hflip", mirroredOver: "--vflip"} {
		s := usual()
		s.Turn = turn
		_, flips, _ := strings.Cut(strings.Join(s.command(camera{}), " "), "2000kbps")
		require.Equal(t, want, strings.TrimSpace(flips), turn)
	}
}

func TestSixtyFramesNeedASmallerPicture(t *testing.T) {
	s := usual()
	s.Resolution, s.FrameRate = fullHD, fastRate
	require.ErrorIs(t, s.check(), errTooFast)
	s.Resolution = "1280x720"
	require.NoError(t, s.check())
	s.Turn = "; reboot"
	require.Error(t, s.check())
}

func TestASlowReaderGetsEveryPicture(t *testing.T) {
	r := setUp(t, fakeCamera+`big=$(head -c 300000 /dev/zero | tr '\000' x); for n in 1 2 3 4; do pic "$big$n" "$n"; done`)
	r.Look(t.Context())
	res := r.watch(t)
	require.Equal(t, http.StatusOK, res.status)
	require.Equal(t, "video/mp2t", res.kind)
	require.Never(t, func() bool { _, why := r.player(camera{}).state(); return why != "" }, 200*time.Millisecond, often)
	texts, _ := pictures(t, res, 4)
	require.Len(t, texts, 4)
	for i, got := range texts {
		require.Equal(t, strings.Repeat("x", 300000)+strconv.Itoa(i+1), got)
	}
}

func TestANewReaderTakesTheCameraFromTheOneBefore(t *testing.T) {
	r := setUp(t, fakeCamera+`pic "$$" 0; pic "$$" 33; exec sleep 60`)
	r.Look(t.Context())
	first := r.watch(t)
	was := firstPicture(t, first)
	second := r.watch(t)
	require.NotEqual(t, was, firstPicture(t, second))
	requireEnded(t, first)
}

func TestNewSettingsRestartTheCamera(t *testing.T) {
	r := setUp(t, fakeCamera+`pic "$1" 0; pic "$1" 33; exec sleep 60`)
	r.Look(t.Context())
	before := r.watch(t)
	require.Equal(t, "1280x720", firstPicture(t, before))
	change := usual()
	change.Resolution = "640x480"
	require.Equal(t, http.StatusOK, r.call(t, http.MethodPut, "/cameras/csi", change).status)
	requireEnded(t, before)
	require.Equal(t, "640x480", firstPicture(t, r.watch(t)))
	r.Stop()
	_, why := r.player(camera{}).state()
	require.Empty(t, why, "a stop the owner asked for is not a fault")
}

func TestThePageSaysWhyThereIsNoVideo(t *testing.T) {
	r := setUp(t, `echo "ERROR: *** Camera is in use ***" >&2; exit 255`)
	require.Equal(t, http.StatusServiceUnavailable, r.watch(t).status, "nothing was looked for yet")
	r.Look(t.Context())
	require.Empty(t, text(t, r.watch(t)))
	require.Eventually(t, func() bool {
		return strings.Contains(text(t, r.call(t, http.MethodGet, "/page", nil)), "Camera is in use")
	}, patience, often)
}

func TestAReaderThatLeavesIsNotAFault(t *testing.T) {
	r := setUp(t, fakeCamera+`while :; do pic again 0; done`)
	r.Look(t.Context())
	res := r.watch(t)
	p := r.player(camera{})
	p.starting.Lock()
	p.mu.Lock()
	running := p.current
	p.mu.Unlock()
	p.starting.Unlock()
	require.NoError(t, res.Close())
	<-running.done
	live, why := p.state()
	require.False(t, live)
	require.Empty(t, why)
}

func TestTheCameraIsAddedOnceAndStaysRemoved(t *testing.T) {
	r := setUp(t, `true`)
	r.Look(t.Context())
	require.Equal(t, map[string]string{"csi": "extension://@aircast/pi-camera/csi"}, r.aircast.sources)
	delete(r.aircast.sources, "csi")
	r.Look(t.Context())
	require.Empty(t, r.aircast.sources)
	require.Equal(t, http.StatusOK, r.call(t, http.MethodPost, "/cameras/csi/add", nil).status)
	require.Equal(t, 2, r.aircast.added)
}

func TestATakenNameIsShown(t *testing.T) {
	r := setUp(t, `true`)
	r.aircast.sources["csi"] = "rtsp://192.168.1.64:554"
	r.Look(t.Context())
	require.Contains(t, text(t, r.call(t, http.MethodGet, "/page", nil)), "this name is taken")
	require.Equal(t, "rtsp://192.168.1.64:554", r.aircast.sources["csi"])
}

func TestTheSettingsSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	want := saved{"csi": {Settings: usual(), Added: true}}
	require.NoError(t, want.write(path))
	got, err := load(path)
	require.NoError(t, err)
	require.Equal(t, want, got)
}
