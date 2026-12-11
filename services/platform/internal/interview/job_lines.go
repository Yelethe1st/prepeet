package interview

import "strings"

// JobLines splits an advert into the sentences a model is shown.
//
// Lines rather than a wall of text, and the whole description is not sent: the
// model is told what the job asks for, not given an advert to read. Bounded by
// BuildGrounding, so a very long description contributes its opening rather
// than crowding out the conversation.
func JobLines(description string) []string {
	var lines []string
	for _, line := range strings.Split(description, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(line, "-*• \t"))
		// Short lines are headings and page furniture, and a heading offered
		// as something the job asks for reads as a requirement nobody wrote.
		if len(trimmed) < 12 {
			continue
		}
		lines = append(lines, trimmed)
	}
	return lines
}
