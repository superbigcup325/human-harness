// Package richtext describes bot-authored emphasis without parsing markup.
package richtext

import "strings"

type Span struct {
	Text string
	Bold bool
}

type Message [][]Span

// Headed emphasizes the first line and preserves the remaining text literally.
func Headed(text string) Message {
	lines := strings.Split(text, "\n")
	m := make(Message, len(lines))
	for i, line := range lines {
		m[i] = []Span{{Text: line, Bold: i == 0}}
	}
	return m
}

// Help additionally highlights command names in bot-authored examples.
func Help(text string) Message {
	m := Headed(text)
	for i := 1; i < len(m); i++ {
		line := m[i][0].Text
		prefix, cmd, _ := strings.Cut(line, "/")
		if prefix != "" && prefix != "@Bot " || cmd == "" {
			continue
		}
		end := strings.IndexAny(cmd, " ：")
		if end < 0 {
			end = len(cmd)
		}
		name := prefix + "/" + cmd[:end]
		m[i] = []Span{{Text: name, Bold: true}}
		if rest := cmd[end:]; rest != "" {
			m[i] = append(m[i], Span{Text: rest})
		}
	}
	return m
}

func (m Message) String() string {
	var out strings.Builder
	for i, line := range m {
		if i > 0 {
			out.WriteByte('\n')
		}
		for _, s := range line {
			out.WriteString(s.Text)
		}
	}
	return out.String()
}
