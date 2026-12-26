package target

import (
	"regexp"
	"strconv"
	"strings"
)

// Short forms to declare settings with. Paths are written with dots.

func toggle(path, label, hint string, def bool) Setting {
	return Setting{Path: strings.Split(path, "."), Label: label, Hint: hint, Kind: Switch, Default: strconv.FormatBool(def)}
}

func choice(path, label, hint, def string, options ...Option) Setting {
	return Setting{Path: strings.Split(path, "."), Label: label, Hint: hint, Kind: Choice, Default: def, Options: options}
}

func text(path, label, hint, example string) Setting {
	return Setting{Path: strings.Split(path, "."), Label: label, Hint: hint, Kind: Text, Default: example}
}

func number(path, label, hint, def string) Setting {
	return Setting{Path: strings.Split(path, "."), Label: label, Hint: hint, Kind: Number, Default: def}
}

func items(path, label, hint, example string) Setting {
	return Setting{Path: strings.Split(path, "."), Label: label, Hint: hint, Kind: List, Default: example}
}

// of is a setting only some groups have, see Setting.Groups.
func (s Setting) of(groups ...string) Setting {
	s.Groups = groups
	return s
}

// is says how the value is written, beyond what its kind says.
func (s Setting) is(f form) Setting {
	s.form = f
	return s
}

// also has other words of a client, each with the option it stands for.
func (s Setting) also(words map[string]string) Setting {
	s.Also = words
	return s
}

// inAnyCase is a choice of a client that does not mind the case.
func (s Setting) inAnyCase() Setting {
	s.AnyCase = true
	return s
}

// or has the words a client takes that stand for none of the options.
func (s Setting) or(words string) Setting {
	s.words = regexp.MustCompile(`^(?:` + words + `)$`)
	return s
}

// automatic are the types of groups that pick their member by themselves.
var automatic = []string{"url-test", "fallback", "load-balance"}
