// Package fuzzy provides typo-tolerant matching for Persian/English text.
package fuzzy

import (
	"strings"
	"unicode"
)

var replacer = strings.NewReplacer(
	"ي", "ی", "ى", "ی", "ك", "ک", "ة", "ه", "ۀ", "ه", "أ", "ا", "إ", "ا", "ؤ", "و",
	"‌", " ", "‍", "", "ـ", "", "ً", "", "ٌ", "", "ٍ", "", "َ", "",
	"ُ", "", "ِ", "", "ّ", "", "ْ", "",
	"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
	"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
)

// Tokens normalizes s (Persian/Arabic letter variants, digits, ZWNJ, case) and splits it into words.
func Tokens(s string) []string {
	s = replacer.Replace(strings.ToLower(s))
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func maxEdits(n int) int {
	switch {
	case n <= 3:
		return 0
	case n <= 5:
		return 1
	default:
		return 2
	}
}

// damerau returns the optimal-string-alignment distance (transposition = 1 edit),
// or max+1 as soon as it is certain the distance exceeds max.
func damerau(a, b []rune, max int) int {
	la, lb := len(a), len(b)
	if la-lb > max || lb-la > max {
		return max + 1
	}
	prev2 := make([]int, lb+1)
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			v := min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			cur[j] = v
			rowMin = min(rowMin, v)
		}
		if rowMin > max {
			return max + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[lb]
}

// tokenScore returns 0 when qt does not match any text token, otherwise a score in (0,1].
func tokenScore(qt string, text []string) float64 {
	qr := []rune(qt)
	best := 0.0
	for _, tt := range text {
		var s float64
		switch {
		case tt == qt:
			s = 1
		case strings.HasPrefix(tt, qt):
			s = 0.95
		case len(qr) >= 3 && strings.Contains(tt, qt):
			s = 0.85
		default:
			tr := []rune(tt)
			m := maxEdits(len(qr))
			if m > 0 {
				if d := damerau(qr, tr, m); d <= m {
					s = 0.8 - 0.15*float64(d)
				} else if len(tr) > len(qr) {
					// typo inside a longer word: compare against the same-length prefix
					if d := damerau(qr, tr[:len(qr)], m); d <= m {
						s = 0.65 - 0.1*float64(d)
					}
				}
			}
		}
		if s > best {
			best = s
		}
	}
	return best
}

// Score rates how well query matches the given texts. Every query word must match
// (exactly, as a prefix/substring, or within a small edit distance) some word in the
// texts; the result is 0 when it does not, else the average word score in (0,1].
func Score(query string, texts ...string) float64 {
	qt := Tokens(query)
	if len(qt) == 0 {
		return 0
	}
	var all []string
	for _, t := range texts {
		all = append(all, Tokens(t)...)
	}
	if len(all) == 0 {
		return 0
	}
	total := 0.0
	for _, q := range qt {
		s := tokenScore(q, all)
		if s == 0 {
			return 0
		}
		total += s
	}
	return total / float64(len(qt))
}
