package ec

import "errors"

type resource struct{}

func (resource) Close() error { return errors.New("close") }
func (resource) Flush() error { return errors.New("flush") }
func (resource) Save() error  { return errors.New("save") }

func fail() error { return errors.New("fail") }

func check() {
	var r resource
	defer r.Close()
	r.Flush()

	r.Save() // want "Error return value of `\\(ec\\.resource\\)\\.Save` is not checked"
	fail()   // want "unchecked error"

	//lint:ignore errcheck intentional discard above line
	r.Save()

	r.Save() //lint:ignore errcheck intentional discard same line
}
