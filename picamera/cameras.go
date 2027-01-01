package picamera

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	program    = "rpicam-vid"
	listWithin = 20 * time.Second
)

var listed = regexp.MustCompile(`(?m)^(\d+) : (\S+) \[`)

type camera struct {
	index int
	model string
	modes []sensorMode
}

func (c camera) name() string {
	if c.index == 0 {
		return "csi"
	}
	return "csi-" + strconv.Itoa(c.index+1)
}

func attached(ctx context.Context) ([]camera, error) {
	ctx, cancel := context.WithTimeout(ctx, listWithin)
	defer cancel()
	said, err := exec.CommandContext(ctx, program, "--list-cameras").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s --list-cameras: %w: %s", program, err, strings.TrimSpace(string(said)))
	}
	return parseCameras(string(said)), nil
}

func parseCameras(said string) []camera {
	var found []camera
	heads := listed.FindAllStringSubmatchIndex(said, -1)
	for i, h := range heads {
		end := len(said)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		if index, err := strconv.Atoi(said[h[2]:h[3]]); err == nil {
			found = append(found, camera{index: index, model: said[h[4]:h[5]], modes: parseModes(said[h[1]:end])})
		}
	}
	return found
}
