// Package options defines the OptionDef schema that drives mmx's CLI parser.
package options

// OptionType classifies how an OptionDef is parsed on the command line.
//
//   - string:  takes one value (e.g. --region global)
//   - number:  takes one value, validated as a finite number
//   - boolean: bare --flag sets true; --flag=false|true|1|0|yes|no|on|off also accepted
//   - array:   repeatable; each occurrence appends to a []string
type OptionType string

const (
	String  OptionType = "string"
	Number  OptionType = "number"
	Boolean OptionType = "boolean"
	Array   OptionType = "array"
)

// OptionDef describes a single command-line option.
//
// Flag mirrors the mmx CLI convention: "--name <value>" for typed options
// (where <value> may also be [] for arrays) and "--name" for booleans. The
// hyphenated form is converted to camelCase for storage in the parsed map.
type OptionDef struct {
	Flag        string
	Description string
	Type        OptionType
	Required    bool
	Hidden      bool
}

// FlagKey returns the camelCase flag name used in the parsed map,
// e.g. "--max-tokens <n>" → "maxTokens". Returns "" when Flag is malformed.
func (o OptionDef) FlagKey() string {
	s := o.Flag
	if len(s) < 3 || s[0] != '-' || s[1] != '-' {
		return ""
	}
	end := 2
	for end < len(s) {
		c := s[end]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			end++
			continue
		}
		if c == '-' && end+1 < len(s) {
			end++
			continue
		}
		break
	}
	if end == 2 {
		return ""
	}
	return kebabToCamel(s[2:end])
}

func kebabToCamel(s string) string {
	out := make([]byte, 0, len(s))
	upper := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' {
			upper = true
			continue
		}
		if upper {
			if c >= 'a' && c <= 'z' {
				c -= 'a' - 'A'
			}
			upper = false
		}
		out = append(out, c)
	}
	return string(out)
}

// IsBoolean reports whether the option is parsed as boolean.
func (o OptionDef) IsBoolean() bool {
	if o.Type != "" {
		return o.Type == Boolean
	}
	return !byteAny(o.Flag, '<') && !byteAny(o.Flag, '[')
}

func byteAny(s string, b byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return true
		}
	}
	return false
}

// Schema groups options by parse type so the parser can do a single lookup
// per token instead of scanning the OptionDef list.
type Schema struct {
	Booleans map[string]bool
	Numbers  map[string]bool
	Arrays   map[string]bool
}

// BuildSchema returns the type map for parsing.
func BuildSchema(opts []OptionDef) *Schema {
	s := &Schema{
		Booleans: map[string]bool{},
		Numbers:  map[string]bool{},
		Arrays:   map[string]bool{},
	}
	for _, o := range opts {
		key := o.FlagKey()
		if key == "" {
			continue
		}
		switch {
		case o.IsBoolean():
			s.Booleans[key] = true
		case o.Type == Number:
			s.Numbers[key] = true
		case o.Type == Array:
			s.Arrays[key] = true
		}
	}
	return s
}

// GlobalOptions mirrors GLOBAL_OPTIONS in mmx-cli/src/command.ts.
var GlobalOptions = []OptionDef{
	{Flag: "--api-key <key>", Description: "API key (overrides all other auth)"},
	{Flag: "--region <region>", Description: "API region: global (default), cn"},
	{Flag: "--base-url <url>", Description: "API base URL (overrides region)"},
	{Flag: "--output <format>", Description: "Output format: text, json"},
	{Flag: "--timeout <seconds>", Description: "Request timeout (default: 300)", Type: Number},
	{Flag: "--quiet", Description: "Suppress non-essential output"},
	{Flag: "--verbose", Description: "Print HTTP request/response details"},
	{Flag: "--no-color", Description: "Disable ANSI colors and spinners"},
	{Flag: "--dry-run", Description: "Show what would happen without executing"},
	{Flag: "--non-interactive", Description: "Disable interactive prompts (CI/agent mode)"},
	{Flag: "--help", Description: "Show help"},
	{Flag: "--version", Description: "Print version and exit"},
}
