package main

import (
	"math"
	"slices"
	"strings"
)

const (
	jaroWinklerThreshold    = 0.7
	jaroWinklerWeight       = 0.1
	jaroWinklerPrefixLimit  = 4
	suggestShortInputLength = 3
	suggestLongThreshold    = 0.834
	suggestShortThreshold   = 0.77
	suggestTypoRatio        = 0.25
)

func spellNormalize(s string) string { return strings.ReplaceAll(strings.ToLower(s), "@", "") }

// spellSuggestions mirrors Ruby's DidYouMean::SpellChecker, which brew uses for "Did you mean ...?".
func spellSuggestions(dictionary []string, input string) []string {
	normalized := spellNormalize(input)
	threshold := suggestShortThreshold
	if len([]rune(normalized)) > suggestShortInputLength {
		threshold = suggestLongThreshold
	}
	type scored struct {
		word  string
		score float64
	}
	var words []scored
	for _, w := range dictionary {
		if jaroWinkler(spellNormalize(w), normalized) >= threshold && w != input {
			words = append(words, scored{w, jaroWinkler(w, normalized)})
		}
	}
	// Ruby's sort_by then reverse: ties come out in reverse dictionary order.
	slices.SortStableFunc(words, func(a, b scored) int {
		switch {
		case a.score < b.score:
			return -1
		case a.score > b.score:
			return 1
		}
		return 0
	})
	slices.Reverse(words)

	typoLimit := int(math.Ceil(float64(len([]rune(normalized))) * suggestTypoRatio))
	var out []string
	for _, w := range words {
		if levenshtein(spellNormalize(w.word), normalized) <= typoLimit {
			out = append(out, w.word)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, w := range words {
		lw := spellNormalize(w.word)
		length := min(len([]rune(normalized)), len([]rune(lw)))
		if levenshtein(lw, normalized) < length {
			return []string{w.word}
		}
	}
	return nil
}

func jaroWinkler(a, b string) float64 {
	jaro := jaroDistance(a, b)
	if jaro <= jaroWinklerThreshold {
		return jaro
	}
	ra, rb := []rune(a), []rune(b)
	prefix := 0
	for i := 0; i < len(ra) && i < len(rb) && i < jaroWinklerPrefixLimit && ra[i] == rb[i]; i++ {
		prefix++
	}
	return jaro + float64(prefix)*jaroWinklerWeight*(1-jaro)
}

func jaroDistance(a, b string) float64 {
	r1, r2 := []rune(a), []rune(b)
	if len(r1) > len(r2) {
		r1, r2 = r2, r1
	}
	l1, l2 := len(r1), len(r2)
	window := max(l2/2-1, 0)
	flags1 := make([]bool, l1)
	flags2 := make([]bool, l2)
	matches := 0.0
	for i := range l1 {
		for j := max(i-window, 0); j <= i+window && j < l2; j++ {
			if !flags2[j] && r1[i] == r2[j] {
				flags2[j], flags1[i] = true, true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}
	transpositions := 0.0
	k := 0
	for i := range l1 {
		if !flags1[i] {
			continue
		}
		j := k
		for j < l2 && !flags2[j] {
			j++
		}
		if j < l2 {
			k = j + 1
		} else {
			j = l2
		}
		if j >= l2 || r1[i] != r2[j] {
			transpositions++
		}
	}
	transpositions = math.Floor(transpositions / 2)
	return (matches/float64(l1) + matches/float64(l2) + (matches-transpositions)/matches) / 3
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// orSentence joins words as Utils::Text.to_sentence does with "or".
func orSentence(words []string) string {
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	case 2:
		return words[0] + " or " + words[1]
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}
