package pdfrender

import (
	"math/bits"
	"slices"
	"unicode/utf8"
)

const (
	asciiWordBits = 64
	asciiBitMask  = 0x3f
)

type fontGlyphSet struct {
	asciiLo  uint64
	asciiHi  uint64
	nonASCII map[rune]struct{}
}

// FontGlyphRegistry tracks used glyphs per font for later subsetting using a
// 128-bit ASCII bitset plus a lazy overflow set for non-ASCII runes.
type FontGlyphRegistry struct {
	used map[string]*fontGlyphSet
}

func NewFontGlyphRegistry() *FontGlyphRegistry {
	return &FontGlyphRegistry{}
}

func (g *FontGlyphRegistry) Record(fontFace, text string) {
	if g == nil || fontFace == "" || text == "" {
		return
	}
	if g.used == nil {
		g.used = make(map[string]*fontGlyphSet)
	}
	set := g.used[fontFace]
	if set == nil {
		set = &fontGlyphSet{}
		g.used[fontFace] = set
	}
	for i := 0; i < len(text); {
		b := text[i]
		if b < utf8.RuneSelf {
			if b < asciiWordBits {
				set.asciiLo |= uint64(1) << b
			} else {
				set.asciiHi |= uint64(1) << (b - asciiWordBits)
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		if set.nonASCII == nil {
			set.nonASCII = make(map[rune]struct{})
		}
		set.nonASCII[r] = struct{}{}
		i += size
	}
}

func (g *FontGlyphRegistry) UsedGlyphs(fontFace string) []rune {
	if g == nil {
		return nil
	}
	set := g.used[fontFace]
	if set == nil {
		return nil
	}
	total := bits.OnesCount64(set.asciiLo) + bits.OnesCount64(set.asciiHi) + len(set.nonASCII)
	if total == 0 {
		return nil
	}
	result := make([]rune, 0, total)
	for w := set.asciiLo; w != 0; w &= w - 1 {
		bit := bits.TrailingZeros64(w) & asciiBitMask
		result = append(result, rune(bit))
	}
	for w := set.asciiHi; w != 0; w &= w - 1 {
		bit := bits.TrailingZeros64(w) & asciiBitMask
		result = append(result, rune(asciiWordBits+bit))
	}
	if len(set.nonASCII) > 0 {
		nonASCIIStart := len(result)
		for character := range set.nonASCII {
			result = append(result, character)
		}
		slices.Sort(result[nonASCIIStart:])
	}
	return result
}

func (g *FontGlyphRegistry) Snapshot() map[string][]rune {
	result := make(map[string][]rune)
	if g == nil {
		return result
	}
	for font := range g.used {
		result[font] = g.UsedGlyphs(font)
	}
	return result
}
