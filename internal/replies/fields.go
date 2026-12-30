package replies

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// fields are what can stand in a reply. Custom attributes come with C2.
var fields = []string{"user.name", "user.first_name", "user.email", "user.phone", "company.name", "teammate.name", "teammate.first_name"}

var (
	placeholder = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	// The description of Intercom's API has both kinds of quotes.
	inside = regexp.MustCompile(`^\s*([\w.]+)\s*(?:\|\s*fallback:\s*(?:"([^"]*)"|'([^']*)')\s*)?$`)
)

// unknown returns a message about the first field that can't be filled in, or empty text.
func unknown(text string) string {
	for _, found := range placeholder.FindAllStringSubmatch(text, -1) {
		if m := inside.FindStringSubmatch(found[1]); m == nil || !slices.Contains(fields, m[1]) {
			return fmt.Sprintf("There is no field %s.", found[0])
		}
	}
	return ""
}

// fill puts the values into text, once: a value that looks like a field stays as it is.
// It also returns the fields that have neither a value nor a fallback. They stay in the text.
func fill(text string, values map[string]string) (string, []string) {
	missing := []string{}
	filled := placeholder.ReplaceAllStringFunc(text, func(found string) string {
		m := inside.FindStringSubmatch(strings.Trim(found, "{}"))
		if m == nil {
			return found
		}
		if value := values[m[1]]; value != "" {
			return value
		}
		if strings.Contains(found, "|") {
			return m[2] + m[3]
		}
		if !slices.Contains(missing, found) {
			missing = append(missing, found)
		}
		return found
	})
	return filled, missing
}

// oneLine is a name as it can stand in a sentence.
func oneLine(name string) string { return strings.Join(strings.Fields(name), " ") }

func firstWord(name string) string {
	first, _, _ := strings.Cut(oneLine(name), " ")
	return first
}
