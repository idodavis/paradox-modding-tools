package agent

import (
	"maps"
	"regexp"
	"strings"

	"paradox-modding-tools/internal/files"
)

// placeholderValues are what the placeholders of an OfferedAgent stand for: {name} a text or a list
// of texts by its name, and {name/path} the path below it. Of a list, only the paths that are on
// disk count.
type placeholderValues struct {
	texts map[string]string
	lists map[string][]string
}

var placeholder = regexp.MustCompile(`\{([a-z_]+(?:/[^{}]*)?)\}`)

// fill returns a value of an agent's settings with its placeholders filled in. An element of a list
// that holds a placeholder for a list is there once for each of that list's members, and not at all
// where it has none. Anywhere else the members are joined by commas.
func (p placeholderValues) fill(value any) any {
	switch value := value.(type) {
	case string:
		return p.fillText(value)

	case []any:
		filled := []any{}
		for _, element := range value {
			filled = append(filled, p.fillElement(element)...)
		}

		return filled

	case map[string]any:
		filled := map[string]any{}
		for key, member := range value {
			filled[key] = p.fill(member)
		}

		return filled
	}

	return value
}

// fillTexts is fill for a list of texts.
func (p placeholderValues) fillTexts(texts []string) []string {
	var filled []string
	for _, text := range texts {
		for _, element := range p.fillElement(text) {
			filled = append(filled, element.(string))
		}
	}

	return filled
}

// fillVariables returns variables for a program, each as NAME=value. One with no value is left out.
func (p placeholderValues) fillVariables(variables map[string]string) []string {
	var filled []string
	for name, text := range variables {
		if value := p.fillText(text); value != "" {
			filled = append(filled, name+"="+value)
		}
	}

	return filled
}

func (p placeholderValues) fillText(text string) string {
	return placeholder.ReplaceAllStringFunc(text, func(written string) string {
		members, _ := p.resolve(written[1 : len(written)-1])

		return strings.Join(members, ",")
	})
}

func (p placeholderValues) fillElement(element any) []any {
	name, ok := p.findList(element)
	if !ok {
		return []any{p.fill(element)}
	}

	var filled []any
	members, _ := p.resolve(name)
	for _, member := range members {
		one := placeholderValues{texts: map[string]string{name: member}, lists: p.lists}
		maps.Copy(one.texts, p.texts)
		filled = append(filled, one.fill(element))
	}

	return filled
}

// findList returns what stands in the first placeholder for a list that a text holds, or a text of
// a map.
func (p placeholderValues) findList(element any) (string, bool) {
	switch element := element.(type) {
	case string:
		for _, match := range placeholder.FindAllStringSubmatch(element, -1) {
			if _, isList := p.resolve(match[1]); isList {
				return match[1], true
			}
		}

	case map[string]any:
		for _, member := range element {
			if name, ok := p.findList(member); ok {
				return name, true
			}
		}
	}

	return "", false
}

// resolve returns the texts that what stands in a placeholder is filled with, and whether they are
// those of a list.
func (p placeholderValues) resolve(name string) (members []string, isList bool) {
	if text, ok := p.texts[name]; ok {
		return []string{text}, false
	}

	name, below, hasBelow := strings.Cut(name, "/")
	if text, ok := p.texts[name]; ok {
		return []string{files.Join(text, below)}, false
	}

	for _, member := range p.lists[name] {
		path := files.Join(member, below)
		switch {
		case !hasBelow:
			members = append(members, member)
		case files.IsFile(path) || files.IsFolder(path):
			members = append(members, path)
		}
	}
	_, isList = p.lists[name]

	return members, isList
}
