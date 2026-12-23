package names

import (
	"fmt"
	"strings"
	"unicode"
)

func Split(raw string) (first, last, display, norm string, err error) {
	parts := strings.Fields(strings.TrimSpace(raw))
	if len(parts) != 2 {
		return "", "", "", "", fmt.Errorf("формат: Имя Фамилия")
	}
	if !lettersOnly(parts[0]) || !lettersOnly(parts[1]) {
		return "", "", "", "", fmt.Errorf("только буквы")
	}
	first = capWord(parts[0])
	last = capWord(parts[1])
	display = first + " " + last
	norm = Norm(display)
	return first, last, display, norm, nil
}

func Norm(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func lettersOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r == '-' {
			continue
		}
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

func capWord(s string) string {
	runes := []rune(strings.ToLower(s))
	if len(runes) == 0 {
		return s
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
