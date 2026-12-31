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
	for _, m := range listed.FindAllStringSubmatch(said, -1) {
		if index, err := strconv.Atoi(m[1]); err == nil {
			found = append(found, camera{index: index, model: m[2]})
		}
	}
	return found
}
