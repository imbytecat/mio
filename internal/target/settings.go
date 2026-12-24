package target

import (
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
