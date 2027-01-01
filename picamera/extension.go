package picamera

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/aircast-one/aircast-pi-camera/internal/api"
)

const (
	lookEvery  = 5 * time.Second
	outputName = "video.h264"
)

var (
	errNoCamera = errors.New("there is no such camera on the ribbon cable")
	errLooking  = errors.New("still looking for the camera")
)

type Service struct {
	path    string
	output  string
	list    func(context.Context) ([]camera, error)
	aircast aircast
	command func(Settings, camera) []string
	log     *slog.Logger

	mu       sync.Mutex
	saved    saved
	cameras  []camera
	looked   bool
	lookErr  string
	addError map[string]string
	players  map[string]*player
}

type CameraView struct {
	Name     string   `json:"name"`
	Model    string   `json:"model"`
	Live     bool     `json:"live"`
	Error    string   `json:"error,omitempty" description:"Why there is no video"`
	AddError string   `json:"addError,omitempty" description:"Why the camera is not in Aircast yet"`
	Settings Settings `json:"settings"`
}

type CameraRequest struct {
	Name string `path:"camera" json:"-"`
}

type CameraChange struct {
	CameraRequest
	Settings
}

type Done struct {
	Status string `json:"status"`
}

func New(path string, list func(context.Context) ([]camera, error), a aircast, command func(Settings, camera) []string, log *slog.Logger) (*Service, error) {
	s, err := load(path)
	if err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	output := filepath.Join(filepath.Dir(path), outputName)
	if err := os.Symlink("/dev/stdout", output); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("prepare the video output: %w", err)
	}
	return &Service{path: path, output: output, list: list, aircast: a, command: command, log: log, saved: s, addError: map[string]string{}, players: map[string]*player{}}, nil
}

func Run(ctx context.Context, log *slog.Logger, dirs api.Dirs) error {
	s, err := New(filepath.Join(dirs.State, "settings.json"), attached, aircast{url: aircastURL}, Settings.command, log)
	if err != nil {
		return err
	}
	h, err := api.Handler("Raspberry Pi camera", s.Routes())
	if err != nil {
		return err
	}
	defer s.Stop()
	go s.follow(ctx)
	return api.Serve(ctx, dirs.Runtime, h)
}

func (s *Service) Stop() {
	for _, c := range s.found() {
		s.player(c).stop()
	}
}

func (s *Service) Routes() []api.Route {
	return []api.Route{
		{Pattern: "GET /cameras", Summary: "The cameras on the ribbon cables, whether they give video, and their settings", Response: []CameraView{}, Handle: s.getCameras},
		{Pattern: "PUT /cameras/{camera}", Summary: "Change the picture of a camera", Request: CameraChange{}, Response: Done{}, Handle: s.putCamera},
		{Pattern: "POST /cameras/{camera}/add", Summary: "Add a camera to Aircast again after it was removed there", Request: CameraRequest{}, Response: Done{}, Handle: s.addCamera},
		{Pattern: "GET /cameras/{camera}/video", Summary: "The video of a camera as MPEG-TS, until the connection closes. A new reader takes it from the one before", Request: CameraRequest{}, Response: struct{}{}, Stream: s.getVideo},
		{Pattern: "GET /page", Summary: "The settings page", Response: struct{}{}, Handle: s.getPage},
	}
}

func (s *Service) follow(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		s.Look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) Look(ctx context.Context) {
	if len(s.found()) == 0 {
		s.search(ctx)
	}
	for _, c := range s.found() {
		if s.settings(c).Added {
			continue
		}
		if err := s.add(ctx, c); err != nil && ctx.Err() == nil {
			s.log.Warn("could not add the camera to Aircast", "camera", c.name(), "err", err)
		}
	}
}

func (s *Service) search(ctx context.Context) {
	cameras, err := s.list(ctx)
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.looked, s.cameras, s.lookErr = true, cameras, ""
	if err != nil {
		s.lookErr = err.Error()
		s.log.Warn("could not look for cameras", "err", err)
	}
}

func (s *Service) found() []camera {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cameras)
}

func (s *Service) settings(c camera) savedCamera {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved.of(c)
}

func (s *Service) named(name string) (camera, error) {
	s.mu.Lock()
	cameras, looked := s.cameras, s.looked
	s.mu.Unlock()
	if !looked {
		return camera{}, api.Unavailable(errLooking)
	}
	i := slices.IndexFunc(cameras, func(c camera) bool { return c.name() == name })
	if i < 0 {
		return camera{}, &api.Error{Status: http.StatusNotFound, Err: errNoCamera}
	}
	return cameras[i], nil
}

func (s *Service) add(ctx context.Context, c camera) error {
	err := s.aircast.add(ctx, c.name())
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.addError[c.name()] = err.Error()
		return err
	}
	delete(s.addError, c.name())
	next := s.saved.of(c)
	next.Added = true
	return s.save(c, next)
}

func (s *Service) save(c camera, next savedCamera) error {
	all := maps.Clone(s.saved)
	all[c.name()] = next
	if err := all.write(s.path); err != nil {
		return err
	}
	s.saved = all
	return nil
}

func (s *Service) getCameras(*http.Request) (any, error) { return s.views(), nil }

func (s *Service) views() []CameraView {
	s.mu.Lock()
	defer s.mu.Unlock()
	views := make([]CameraView, len(s.cameras))
	for i, c := range s.cameras {
		views[i] = CameraView{Name: c.name(), Model: c.model, AddError: s.addError[c.name()], Settings: s.saved.of(c).Settings}
		if p := s.players[c.name()]; p != nil {
			views[i].Live, views[i].Error = p.state()
		}
	}
	return views
}

func (s *Service) putCamera(r *http.Request) (any, error) {
	c, err := s.named(r.PathValue("camera"))
	if err != nil {
		return nil, err
	}
	var change Settings
	if err := api.Decode(r, &change); err != nil {
		return nil, err
	}
	if err := change.check(); err != nil {
		return nil, err
	}
	if err := s.change(c, change); err != nil {
		return nil, err
	}
	s.player(c).stop()
	return Done{Status: "saved"}, nil
}

func (s *Service) change(c camera, to Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(c, savedCamera{Settings: to, Added: s.saved.of(c).Added})
}

func (s *Service) player(c camera) *player {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[c.name()] == nil {
		s.players[c.name()] = &player{output: s.output}
	}
	return s.players[c.name()]
}

func (s *Service) getVideo(w http.ResponseWriter, r *http.Request) error {
	c, err := s.named(r.PathValue("camera"))
	if err != nil {
		return err
	}
	command := func() []string { return s.command(s.settings(c).Settings, c) }
	if err := s.player(c).play(w, command); err != nil {
		return api.Unavailable(err)
	}
	return nil
}

func (s *Service) addCamera(r *http.Request) (any, error) {
	c, err := s.named(r.PathValue("camera"))
	if err != nil {
		return nil, err
	}
	if err := s.add(r.Context(), c); err != nil {
		return nil, api.Unavailable(err)
	}
	return Done{Status: "added"}, nil
}
