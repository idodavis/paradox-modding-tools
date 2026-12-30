package lang

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
)

var scalarKinds = map[string]ValueKind{
	"boolean": ValueBool,
	"number":  ValueNumber,
	"date":    ValueDate,
	"string":  ValueString,
	"color":   ValueColor,
}

var blockShapes = map[string]Shape{
	"block":          ShapeFields,
	"open block":     "",
	"trigger block":  ShapeTriggers,
	"effect block":   ShapeEffects,
	"modifier block": ShapeModifiers,
	"formula block":  ShapeFormula,
	"weight block":   ShapeWeight,
	"text block":     ShapeChoice,
}

// FromFactsType converts a validated facts.Type into a Spec, expanding named block and enum
// references from blocks and enums.
func FromFactsType(
	t facts.Type, src facts.Source,
	blocks map[string]facts.Block, enums map[string][]string,
) *Spec {
	return convertFactsType(t, src, blocks, enums, make(map[string]bool))
}

func convertFactsType(
	t facts.Type, src facts.Source,
	blocks map[string]facts.Block, enums map[string][]string,
	visited map[string]bool,
) *Spec {
	spec := &Spec{Source: src}
	if t.Required {
		spec.Required = RequirementAlways
	}

	for _, term := range t.Terms {
		applyFactsTerm(spec, term, src, blocks, enums, visited)
	}

	collapseContextShapes(spec)

	return spec
}

func applyFactsTerm(
	dst *Spec, term facts.Term, src facts.Source,
	blocks map[string]facts.Block, enums map[string][]string,
	visited map[string]bool,
) {
	switch term.Kind {
	case facts.TermScalar:
		kind := scalarKinds[term.Name]
		dst.AddValue(ValueSpec{Kind: kind})
		if kind == ValueNumber {
			dst.TakesScriptValues = true
		}

	case facts.TermFilePath:
		dst.AddValue(ValueSpec{Kind: ValueReference, Database: FilesDatabase})

	case facts.TermScope:
		dst.AddValue(ValueSpec{Kind: ValueScope})

	case facts.TermAny:
		dst.AddValue(ValueSpec{Kind: ValueAny})

	case facts.TermLiteral:
		dst.AddValue(ValueSpec{Kind: ValueEnum, Enum: []string{term.Name}})

	case facts.TermRef, facts.TermNewRef, facts.TermEarlierRef:
		dst.AddValue(ValueSpec{
			Kind:            ValueReference,
			Database:        term.Database,
			Defines:         term.Kind == facts.TermNewRef,
			MustBeReadFirst: term.Kind == facts.TermEarlierRef,
			Stem:            term.Stem,
		})

	case facts.TermList:
		if dst.ValueKind == "" {
			dst.ValueKind = ValueBlock
		}

		dst.ElementDatabase = cmp.Or(dst.ElementDatabase, term.Database)

	case facts.TermBlock:
		if dst.ValueKind == "" {
			dst.ValueKind = ValueBlock
		}

		dst.AddShape(blockShapes[term.Name])

	case facts.TermNamed:
		applyNamedTerm(dst, term.Name, src, blocks, enums, visited)
	}
}

func applyNamedTerm(
	dst *Spec, name string, src facts.Source,
	blocks map[string]facts.Block, enums map[string][]string,
	visited map[string]bool,
) {
	if words, ok := enums[name]; ok {
		dst.AddValue(ValueSpec{Kind: ValueEnum, Enum: words})

		return
	}

	blk, ok := blocks[name]
	if !ok || visited[name] {
		return
	}

	visited[name] = true
	defer delete(visited, name)

	blkSrc := blk.Source
	if blkSrc.Kind == 0 {
		blkSrc = src
	}

	if blk.Accepts.Set {
		for _, term := range blk.Accepts.Terms {
			applyFactsTerm(dst, term, blkSrc, blocks, enums, visited)
		}
	} else if dst.ValueKind == "" {
		dst.ValueKind = ValueBlock
	}

	ApplyFactsFields(dst, blk.Fields, blkSrc, blocks, enums, visited, false)
}

func collapseContextShapes(spec *Spec) {
	if len(spec.MoreShapes) == 0 {
		return
	}

	contexts := 0
	for _, shape := range append([]Shape{spec.Shape}, spec.MoreShapes...) {
		if shape == ShapeEffects || shape == ShapeTriggers || shape == ShapeFormula {
			contexts++
		}
	}

	if contexts >= 2 {
		spec.Shape = ShapeAround
		spec.MoreShapes = nil
	}
}

// ApplyFactsFields populates child fields on dst from a facts entry's fields mapping. When
// weightedNumbers is true (control_flow entries), an "any number" field marks Weighted.
func ApplyFactsFields(
	dst *Spec, fields facts.FieldMap, src facts.Source,
	blocks map[string]facts.Block, enums map[string][]string,
	visited map[string]bool, weightedNumbers bool,
) {
	if visited == nil {
		visited = make(map[string]bool)
	}

	for _, item := range fields {
		childSrc := src
		if item.Item.IsBlank() {
			childSrc = facts.Observed
		}

		child := convertFactsType(item.Item, childSrc, blocks, enums, visited)
		key := item.Name
		switch {
		case key == "*":
			key = AnyKey

		case key == "any number":
			key = jomini.NumberKey
			if weightedNumbers {
				child.Weighted = true
			}

		case key == "any date":
			key = jomini.NumberKey

		case strings.HasPrefix(key, "key from "):
			dst.KeysDatabase = strings.TrimPrefix(key, "key from ")
			key = AnyKey
		}

		if dst.Fields == nil {
			dst.Fields = make(map[string]*Spec, len(fields))
		}

		if existing := dst.Fields[key]; existing != nil {
			existing.Merge(child)
		} else {
			dst.Fields[key] = child
		}
	}
}

// ExtractBlockShapes returns the ordered script block shapes mentioned in t.Terms.
func ExtractBlockShapes(t facts.Type) []Shape {
	var shapes []Shape
	for _, term := range t.Terms {
		if term.Kind != facts.TermBlock {
			continue
		}

		if shape := blockShapes[term.Name]; shape != "" && !slices.Contains(shapes, shape) {
			shapes = append(shapes, shape)
		}
	}

	return shapes
}
