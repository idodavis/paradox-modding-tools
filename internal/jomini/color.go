package jomini

import (
	"cmp"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// A Color is a color as red, green, blue and alpha, each from 0 to 1.
type Color struct {
	R float64 `json:"r"`
	G float64 `json:"g"`
	B float64 `json:"b"`
	A float64 `json:"a"`
}

// ToCSS returns the color as rgba(red, green, blue, alpha), the first three out of 255.
func (c Color) ToCSS() string {
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", toByte(c.R), toByte(c.G), toByte(c.B),
		strconv.FormatFloat(c.A, 'f', -1, 64))
}

// A ColorBlock is a color as script writes it: the tag before its block and the parts in it, as
// rgb and 255 0 0 in rgb { 255 0 0 }. It may also be a block to copy, which sets the tag, the
// scale and whether there is an alpha for a color that has no block of its own.
type ColorBlock struct {
	Tag   ColorTag
	Parts []string
}

// ToColorBlock returns the color block a statement writes, and false where its value is not a
// block of numbers, or is a block with no tag and other than three or four of them. A block whose
// tag is not one of a color is returned with true, and ToColor reports false for it.
func (t *Tree) ToColorBlock(statement int32) (ColorBlock, bool) {
	current := t.Statements[statement]
	if !current.IsBlock() {
		return ColorBlock{}, false
	}

	block := ColorBlock{Tag: ColorTag(t.TextAt(current.Tag))}
	for child := range t.Children(statement) {
		if !t.Statements[child].IsValueAlone() {
			return ColorBlock{}, false
		}

		block.Parts = append(block.Parts, t.TextAt(t.Statements[child].Value))
	}

	tagRule, _ := lookupColorTagRule(block.Tag)
	if _, ok := toNumbers(tagRule, block.Parts); !ok {
		return ColorBlock{}, false
	}

	if block.Tag == ColorTagNone && (len(block.Parts) < 3 || len(block.Parts) > 4) {
		return ColorBlock{}, false
	}

	return block, true
}

// ToColor returns the color a statement writes, and false where it writes none.
func (t *Tree) ToColor(statement int32) (Color, bool) {
	block, ok := t.ToColorBlock(statement)
	if !ok {
		return Color{}, false
	}

	return block.ToColor()
}

// ToColor returns the color the block writes. It reports false for a tag that is not one of a
// color, for a part that is no number, and for fewer than three numbers.
func (b ColorBlock) ToColor() (Color, bool) {
	tagRule, known := lookupColorTagRule(b.Tag)
	numbers, ok := toNumbers(tagRule, b.Parts)
	if !known || !ok || len(numbers) < 3 {
		return Color{}, false
	}

	scale := pickScale(tagRule, numbers)
	red, green, blue := numbers[0]/scale, numbers[1]/scale, numbers[2]/scale
	if tagRule.HSV {
		red, green, blue = hsvToRGB(numbers[0]/cmp.Or(tagRule.Hue, 1), numbers[1]/scale, numbers[2]/scale)
	}

	alpha := 1.0
	if len(numbers) > 3 {
		alpha = numbers[3] / scale
	}

	return Color{R: clamp(red), G: clamp(green), B: clamp(blue), A: clamp(alpha)}, true
}

// Recolor returns the block with its parts set to write a color as its own parts did: in the same
// scale, with an alpha only where it had one, and a hex number with its 0x as it was. Parts out of
// 1 keep two decimals, and the others are whole. It reports false where ToColor would.
func (b ColorBlock) Recolor(color Color) (ColorBlock, bool) {
	tagRule, known := lookupColorTagRule(b.Tag)
	written, ok := toNumbers(tagRule, b.Parts)
	if !known || !ok || len(written) < 3 {
		return ColorBlock{}, false
	}

	scale := pickScale(tagRule, written)
	numbers := []float64{color.R * scale, color.G * scale, color.B * scale}
	if tagRule.HSV {
		hue, saturation, value := rgbToHSV(color.R, color.G, color.B)
		numbers = []float64{hue * cmp.Or(tagRule.Hue, 1), saturation * scale, value * scale}
	}

	if len(written) > 3 {
		numbers = append(numbers, color.A*scale)
	}

	if tagRule.Hex {
		digits := ""
		if strings.HasPrefix(b.Parts[0], "0x") {
			digits = "0x"
		}

		// Eight digits write the alpha first.
		if len(numbers) == 4 {
			numbers = []float64{numbers[3], numbers[0], numbers[1], numbers[2]}
		}

		for _, number := range numbers {
			digits += fmt.Sprintf("%02x", int(math.Round(number)))
		}

		return ColorBlock{Tag: b.Tag, Parts: []string{digits}}, true
	}

	precision := 1.0
	if scale == 1 {
		precision = 100
	}

	parts := make([]string, len(numbers))
	for i, number := range numbers {
		parts[i] = strconv.FormatFloat(math.Round(number*precision)/precision, 'f', -1, 64)
	}

	return ColorBlock{Tag: b.Tag, Parts: parts}, true
}

// ToText returns the block as script writes it, as rgb { 255 0 0 }, or { 1 0 0 } with no tag.
func (b ColorBlock) ToText() string {
	return strings.TrimSpace(string(b.Tag) + " { " + strings.Join(b.Parts, " ") + " }")
}

// A ColorTag is the tag before a color's block.
type ColorTag string

// The tags script writes a color with.
const (
	// ColorTagNone is a block with no tag, which reads as rgb.
	ColorTagNone ColorTag = ""

	ColorTagRGB ColorTag = "rgb"
	ColorTagHSV ColorTag = "hsv"

	// ColorTagHSV360 has its hue out of 360 and its saturation and value out of 100.
	ColorTagHSV360 ColorTag = "hsv360"

	ColorTagHex ColorTag = "hex"
)

// A colorTagRule says how the parts of a block with one tag are read.
type colorTagRule struct {
	HSV bool // hue, saturation and value, not red, green and blue
	Hex bool // one part of six hex digits, or eight with the alpha first

	// Hue and Parts are what the hue and the other parts are out of: 1 where they are 0. Where
	// both are 0 and it is no hex, pickScale reads the scale from the numbers.
	Hue   float64
	Parts float64
}

// colorTagRules holds each tag that script writes a color with, as the games' files write them:
// rgb, hsv and no tag in their color blocks, hex in CK3's and EU5's, as hex{ 50779b } and
// hex{ 0xff684b33 }, and hsv360 in the coats of arms of Victoria 3 and EU5. That eight hex digits
// open with the alpha was read on the three installs on 2026-12-12: EU5 writes 319 such colors,
// 318 of them opening with ff, as hex{ 0xff684b33 } #buckskin_darkbrown, a dark brown; CK3 and
// Victoria 3 write none.
var colorTagRules = map[ColorTag]colorTagRule{
	ColorTagNone:   {},
	ColorTagHex:    {Hex: true},
	ColorTagHSV:    {HSV: true},
	ColorTagHSV360: {HSV: true, Hue: 360, Parts: 100},
	ColorTagRGB:    {},
}

// lookupColorTagRule returns how the parts of a block with a tag are read, and false for a tag
// that is not one of a color.
func lookupColorTagRule(tag ColorTag) (colorTagRule, bool) {
	tagRule, ok := colorTagRules[tag]

	return tagRule, ok
}

// toNumbers returns the numbers a block's parts write, a hex block's one part giving its bytes. It
// reports false for a part that is no number, and for a hex part that is not six or eight digits.
func toNumbers(tagRule colorTagRule, parts []string) ([]float64, bool) {
	if tagRule.Hex {
		if len(parts) != 1 {
			return nil, false
		}

		channels, err := hex.DecodeString(strings.TrimPrefix(parts[0], "0x"))
		if err != nil || len(channels) != 3 && len(channels) != 4 {
			return nil, false
		}

		// Eight digits write the alpha first. It is put last, where every other block has it.
		if len(channels) == 4 {
			channels = []byte{channels[1], channels[2], channels[3], channels[0]}
		}

		numbers := make([]float64, len(channels))
		for i, channel := range channels {
			numbers[i] = float64(channel)
		}

		return numbers, true
	}

	numbers := make([]float64, len(parts))
	for i, text := range parts {
		number, ok := parseNumber(text)
		if !ok {
			return nil, false
		}

		numbers[i] = number
	}

	return numbers, true
}

// pickScale returns what a block's numbers are out of: an hsv tag's own scale, else 1 where red,
// green and blue are each at most 1, else 255.
func pickScale(tagRule colorTagRule, numbers []float64) float64 {
	switch {
	case tagRule.HSV:
		return cmp.Or(tagRule.Parts, 1)
	case !tagRule.Hex && max(numbers[0], numbers[1], numbers[2]) <= 1:
		return 1
	}

	return 255
}

// hsvToRGB returns the red, green and blue of a hue, a saturation and a value, all from 0 to 1.
func hsvToRGB(hue, saturation, value float64) (red, green, blue float64) {
	sector, fraction := int(hue*6)%6, hue*6-float64(int(hue*6))
	bottom := value * (1 - saturation)
	falling, rising := value*(1-fraction*saturation), value*(1-(1-fraction)*saturation)

	switch sector {
	case 0:
		return value, rising, bottom
	case 1:
		return falling, value, bottom
	case 2:
		return bottom, value, rising
	case 3:
		return bottom, falling, value
	case 4:
		return rising, bottom, value
	}

	return value, bottom, falling
}

func rgbToHSV(red, green, blue float64) (hue, saturation, value float64) {
	value = max(red, green, blue)
	chroma := value - min(red, green, blue)
	if value > 0 {
		saturation = chroma / value
	}

	switch {
	// A gray has no hue.
	case chroma == 0:
	case value == red:
		hue = math.Mod((green-blue)/chroma+6, 6) / 6
	case value == green:
		hue = ((blue-red)/chroma + 2) / 6
	default:
		hue = ((red-green)/chroma + 4) / 6
	}

	return hue, saturation, value
}

func clamp(number float64) float64 { return min(max(number, 0), 1) }

func toByte(number float64) int { return int(number*255 + 0.5) }
