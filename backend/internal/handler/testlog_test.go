package handler

import (
	"bytes"
	"log"
)

// captureLog sends the standard logger to buf until the returned function is called.
func captureLog(buf *bytes.Buffer) func() {
	old := log.Writer()
	log.SetOutput(buf)
	return func() { log.SetOutput(old) }
}
