package picamera

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	packed    = regexp.MustCompile(`'[A-Z]+(\d+)_CSI2P'`)
	modeShape = regexp.MustCompile(`(\d+)x(\d+) \[([\d.]+) fps - \(\d+, \d+\)/(\d+)x(\d+) crop\]`)
)

type sensorMode struct {
	width, height, bits   int
	rate                  float64
	seenWidth, seenHeight int
}

func (m sensorMode) String() string { return fmt.Sprintf("%d:%d:%d:P", m.width, m.height, m.bits) }

func (m sensorMode) seesAllOf(other sensorMode) bool {
	return m.seenWidth >= other.seenWidth && m.seenHeight >= other.seenHeight
}

func parseModes(said string) []sensorMode {
	var modes []sensorMode
	bits := 0
	for line := range strings.Lines(said) {
		if strings.Contains(line, "'") {
			bits = 0
		}
		if m := packed.FindStringSubmatch(line); m != nil {
			bits, _ = strconv.Atoi(m[1])
		}
		m := modeShape.FindStringSubmatch(line)
		if m == nil || bits == 0 {
			continue
		}
		rate, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			continue
		}
		size := func(i int) int { n, _ := strconv.Atoi(m[i]); return n }
		modes = append(modes, sensorMode{width: size(1), height: size(2), bits: bits, rate: rate, seenWidth: size(4), seenHeight: size(5)})
	}
	return modes
}

func fastest(modes []sensorMode, width, height int, rate float64) (sensorMode, bool) {
	fit := slices.DeleteFunc(slices.Clone(modes), func(m sensorMode) bool {
		return m.width < width || m.height < height || m.rate < rate
	})
	if len(fit) == 0 {
		return sensorMode{}, false
	}
	best := slices.MaxFunc(fit, func(a, b sensorMode) int { return cmp.Compare(a.rate, b.rate) })
	narrower := slices.ContainsFunc(fit, func(m sensorMode) bool { return !best.seesAllOf(m) })
	return best, !narrower
}
