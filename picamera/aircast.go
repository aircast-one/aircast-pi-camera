package picamera

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	ownSource      = "extension://@aircast/pi-camera/"
	aircastURL     = "http://127.0.0.1"
	aircastTimeout = 3 * time.Second
	maxAnswer      = 1 << 20
)

type aircast struct{ url string }

func (a aircast) call(ctx context.Context, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, aircastTimeout)
	defer cancel()
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, a.url+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req) //nolint:gosec // G704: aircastd's own address
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		var refused struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(answer, &refused) == nil && refused.Error != "" {
			return errors.New(refused.Error)
		}
		return fmt.Errorf("aircastd answered %d", res.StatusCode)
	}
	return json.Unmarshal(answer, out)
}

func (a aircast) has(ctx context.Context, name string) (bool, error) {
	var settings struct {
		Paths map[string]struct {
			Source string `json:"source"`
		} `json:"paths"`
	}
	if err := a.call(ctx, http.MethodGet, "/api/v1/settings/media", nil, &settings); err != nil {
		return false, err
	}
	return strings.HasPrefix(settings.Paths[name].Source, ownSource), nil
}

func (a aircast) add(ctx context.Context, name string) error {
	there, err := a.has(ctx, name)
	if there || err != nil {
		return err
	}
	source := map[string]string{"source": ownSource + name}
	return a.call(ctx, http.MethodPut, "/api/v1/cameras/"+name+"/source", source, &struct{}{})
}
