package flaglist

import (
	"flag"
	"io"
	"slices"
	"testing"
)

func TestAppend(t *testing.T) {
	var got []string
	flags := flag.NewFlagSet("t", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Func("list", "", Append(&got))

	if err := flags.Parse([]string{"--list= a, b ,,", "--list=c", "--list=", "--list=a"}); err != nil {
		t.Fatal(err)
	}

	if want := []string{"a", "b", "c", "a"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
