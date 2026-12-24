// Package flaglist parses comma-separated flag values.
package flaglist

import "strings"

// Append is a flag.Func that adds each comma-separated item of a value to dst,
// trimmed, skipping empty ones, so a flag can be given a list, be repeated, or
// both.
func Append(dst *[]string) func(string) error {
	return func(v string) error {
		for item := range strings.SplitSeq(v, ",") {
			if item = strings.TrimSpace(item); item != "" {
				*dst = append(*dst, item)
			}
		}
		return nil
	}
}
