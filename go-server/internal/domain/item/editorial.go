package item

import "strings"

type EditorialFilter struct {
	Authors          string   `json:"-"`
	Groups           []string
	SourceIDs        []string `json:",omitempty"`
	Include, Exclude string
	Hours            int
}

func Terms(s string) []string {
	var terms []string
	for _, v := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(",，、;；\n", r) }) {
		if v = strings.TrimSpace(v); v != "" {
			terms = append(terms, v)
		}
	}
	return terms
}
