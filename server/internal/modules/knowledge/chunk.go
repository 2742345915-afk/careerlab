package knowledge

import (
	"regexp"
	"strings"
	"unicode"
)

var sectionStart = regexp.MustCompile(`^(#{1,6}\s+\S|(?:第[一二三四五六七八九十百0-9]+[题章]|[0-9]+[.、．]\s*|[Qq][：:]\s*|问题[：:]\s*|题目[：:]\s*))`)

// CleanText is deliberately conservative: code indentation, tables, answers,
// numbers and original claims survive. Header/footer removal belongs to layout
// parsing, never an unconditional regex over arbitrary document text.
func CleanText(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.Map(func(r rune) rune {
		if r == '\ufeff' || r == 0 || (unicode.IsControl(r) && r != '\n' && r != '\t') {
			return -1
		}
		return r
	}, text)
	lines := strings.Split(text, "\n")
	out := []string{}
	blanks := 0
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			blanks++
			if blanks > 2 {
				continue
			}
		} else {
			blanks = 0
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// Chunks keeps headings and question/answer units together when they fit.
// Fenced code and Markdown tables are not split at apparent headings. Oversized
// units use the bounded Unicode sliding window (1200 runes, overlap 160).
func Chunks(body string) []string {
	body = CleanText(body)
	if body == "" {
		return []string{}
	}
	lines := strings.Split(body, "\n")
	sections := []string{}
	current := []string{}
	fence := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		marker := ""
		if strings.HasPrefix(trimmed, "```") {
			marker = "```"
		}
		if strings.HasPrefix(trimmed, "~~~") {
			marker = "~~~"
		}
		if marker != "" {
			if fence == "" {
				fence = marker
			} else if fence == marker {
				fence = ""
			}
			current = append(current, line)
			continue
		}
		if fence == "" && sectionStart.MatchString(trimmed) && len(current) > 0 {
			sections = append(sections, strings.TrimSpace(strings.Join(current, "\n")))
			current = nil
		}
		current = append(current, line)
	}
	sections = append(sections, strings.TrimSpace(strings.Join(current, "\n")))
	if len(sections) == 1 {
		return slidingChunks(body)
	}
	out := []string{}
	for _, section := range sections {
		if section != "" {
			out = append(out, slidingChunks(section)...)
		}
	}
	return out
}
