package page

type Tone string

const (
	ToneOK        Tone = "ok"
	ToneAttention Tone = "attention"
	ToneProblem   Tone = "problem"
)

const (
	BlockText   = "text"
	BlockAlert  = "alert"
	BlockForm   = "form"
	BlockFolded = "folded"

	FieldSelect   = "select"
	FieldPassword = "password"
)

type Page struct {
	Status   Status    `json:"status"`
	Sections []Section `json:"sections"`
}

type Status struct {
	Text string `json:"text"`
	Tone Tone   `json:"tone"`
}

type Section struct {
	Title  string  `json:"title"`
	Blocks []Block `json:"blocks"`
}

type Block struct {
	Type   string  `json:"type"`
	Title  string  `json:"title,omitempty"`
	Text   string  `json:"text,omitempty"`
	Tone   Tone    `json:"tone,omitempty"`
	Form   *Form   `json:"form,omitempty"`
	Blocks []Block `json:"blocks,omitempty"`
}

type Form struct {
	Label   string  `json:"label"`
	Method  string  `json:"method"`
	Path    string  `json:"path"`
	Success string  `json:"success,omitempty"`
	Fields  []Field `json:"fields,omitempty"`
}

type Field struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type,omitempty"`
	Value       string   `json:"value,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Options     []Option `json:"options,omitempty"`
	Required    bool     `json:"required,omitempty"`
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}
