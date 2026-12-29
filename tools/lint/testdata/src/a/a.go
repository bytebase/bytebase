package a

import (
	"fmt"
	"sort"
)

//lint:ignore forbidigo package-level var suppression
var _ = fmt.Errorf

func bad() error {
	s := []string{"b", "a"}
	sort.Strings(s)                                           // want "use of `sort.Strings` forbidden"
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] }) // want "use of `sort.Slice` forbidden"
	return fmt.Errorf("boom")                                 // want "use of `fmt.Errorf` forbidden"
}

func ignored() error {
	//lint:ignore forbidigo test intentional suppression
	return fmt.Errorf("ok")
}
