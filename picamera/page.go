package picamera

import (
	"net/http"
	"slices"
	"strings"

	"github.com/aircast-one/aircast-pi-camera/internal/page"
)

const noCamera = "Turn the drone off, push the ribbon cable in at both ends, close the clips and turn it on again. The Raspberry Pi looks for the camera only when it starts."

func (s *Service) getPage(*http.Request) (any, error) {
	s.mu.Lock()
	looked, lookErr := s.looked, s.lookErr
	s.mu.Unlock()
	views := s.views()
	switch {
	case !looked:
		return empty("Looking for the camera", page.ToneAttention, "This takes a few seconds."), nil
	case lookErr != "":
		return empty("The camera software does not work", page.ToneProblem, lookErr), nil
	case len(views) == 0:
		return empty("No camera on the ribbon cable", page.ToneProblem, noCamera), nil
	}
	p := page.Page{Status: page.Status{Text: summary(views), Tone: page.ToneOK}}
	if slices.ContainsFunc(views, func(v CameraView) bool { return !v.Live || v.AddError != "" }) {
		p.Status.Tone = page.ToneAttention
	}
	for _, v := range views {
		p.Sections = append(p.Sections, section(v))
	}
	return p, nil
}

func empty(status string, tone page.Tone, text string) page.Page {
	return page.Page{
		Status:   page.Status{Text: status, Tone: tone},
		Sections: []page.Section{{Title: "Camera", Blocks: []page.Block{{Type: page.BlockAlert, Tone: tone, Text: text}}}},
	}
}

func summary(views []CameraView) string {
	parts := make([]string, len(views))
	for i, v := range views {
		parts[i] = v.Model + " · " + label(resolutions, v.Settings.Resolution) + " · " + label(frameRates, v.Settings.FrameRate)
		if !v.Live {
			parts[i] = v.Model + " · no video yet"
		}
	}
	return strings.Join(parts, ", ")
}

func section(v CameraView) page.Section {
	var blocks []page.Block
	if v.Error != "" {
		blocks = append(blocks, page.Block{Type: page.BlockAlert, Tone: page.ToneProblem, Text: "The camera gives no video: " + v.Error})
	}
	if v.AddError != "" {
		blocks = append(blocks, page.Block{Type: page.BlockAlert, Tone: page.ToneAttention, Text: "The camera is not in Aircast yet: " + v.AddError})
	}
	blocks = append(blocks,
		page.Block{Type: page.BlockForm, Form: &page.Form{
			Label: "Save", Method: http.MethodPut, Path: "/cameras/" + v.Name, Success: "Saved.",
			Fields: []page.Field{
				{Name: "resolution", Label: "Resolution", Type: page.FieldSelect, Value: v.Settings.Resolution, Options: resolutions},
				{Name: "frameRate", Label: "Frame rate", Type: page.FieldSelect, Value: v.Settings.FrameRate, Options: frameRates},
				{Name: "bitrateKbps", Label: "Bitrate", Type: page.FieldSelect, Value: v.Settings.Bitrate, Options: bitrates},
				{Name: "turn", Label: "Turn the picture", Type: page.FieldSelect, Value: v.Settings.Turn, Options: turns},
			},
		}},
		page.Block{Type: page.BlockFolded, Title: "Removed the camera from Aircast?", Blocks: []page.Block{
			{Type: page.BlockForm, Form: &page.Form{Label: "Add it again", Method: http.MethodPost, Path: "/cameras/" + v.Name + "/add", Success: "Added as " + v.Name + "."}},
		}})
	return page.Section{Title: "Camera " + v.Name + " (" + v.Model + ")", Blocks: blocks}
}

func label(options []page.Option, value string) string {
	i := slices.IndexFunc(options, func(o page.Option) bool { return o.Value == value })
	if i < 0 {
		return value
	}
	return options[i].Label
}
