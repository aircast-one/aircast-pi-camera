package picamera

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"

	"github.com/google/renameio/v2"

	"github.com/aircast-one/aircast-pi-camera/internal/api"
	"github.com/aircast-one/aircast-pi-camera/internal/page"
)

const (
	fullHD       = "1920x1080"
	fastRate     = "60"
	turnedNone   = "none"
	turnedOver   = "rotated"
	mirrored     = "mirrored"
	mirroredOver = "flipped"
)

var (
	resolutions = []page.Option{{Value: fullHD, Label: "1920 × 1080"}, {Value: "1280x720", Label: "1280 × 720"}, {Value: "640x480", Label: "640 × 480"}}
	frameRates  = []page.Option{{Value: fastRate, Label: "60 fps"}, {Value: "30", Label: "30 fps"}, {Value: "15", Label: "15 fps"}}
	bitrates    = []page.Option{{Value: "8000", Label: "8 Mbit/s"}, {Value: "4000", Label: "4 Mbit/s"}, {Value: "2000", Label: "2 Mbit/s"}, {Value: "1000", Label: "1 Mbit/s"}}
	turns       = []page.Option{{Value: turnedNone, Label: "As mounted"}, {Value: turnedOver, Label: "Upside down"}, {Value: mirrored, Label: "Mirrored left to right"}, {Value: mirroredOver, Label: "Mirrored top to bottom"}}

	errTooFast = errors.New("60 fps needs 1280 × 720 or less")
)

type Settings struct {
	Resolution string `json:"resolution" enum:"1920x1080,1280x720,640x480"`
	FrameRate  string `json:"frameRate" enum:"60,30,15" description:"Frames a second"`
	Bitrate    string `json:"bitrateKbps" enum:"8000,4000,2000,1000"`
	Turn       string `json:"turn" enum:"none,rotated,mirrored,flipped" description:"How the picture is turned"`
}

func usual() Settings {
	return Settings{Resolution: "1280x720", FrameRate: "30", Bitrate: "2000", Turn: turnedNone}
}

func (s Settings) check() error {
	for _, f := range []struct {
		name, value string
		options     []page.Option
	}{{"resolution", s.Resolution, resolutions}, {"frameRate", s.FrameRate, frameRates}, {"bitrateKbps", s.Bitrate, bitrates}, {"turn", s.Turn, turns}} {
		if !slices.ContainsFunc(f.options, func(o page.Option) bool { return o.Value == f.value }) {
			return api.InvalidField(f.name, errors.New("choose one of the options"))
		}
	}
	if s.Resolution == fullHD && s.FrameRate == fastRate {
		return api.InvalidField("frameRate", errTooFast)
	}
	return nil
}

type savedCamera struct {
	Settings
	Added bool `json:"added,omitempty"`
}

type saved map[string]savedCamera

func (s saved) of(c camera) savedCamera {
	if have, ok := s[c.name()]; ok {
		return have
	}
	return savedCamera{Settings: usual()}
}

func load(path string) (saved, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the extension's own settings file
	if errors.Is(err, fs.ErrNotExist) {
		return saved{}, nil
	}
	if err != nil {
		return nil, err
	}
	s := saved{}
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	for _, c := range s {
		if err := c.check(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s saved) write(path string) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return renameio.WriteFile(path, raw, 0o600)
}
