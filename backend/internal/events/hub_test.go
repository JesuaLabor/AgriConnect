package events

import "testing"

func TestHubDeliversOnlyToThePerson(t *testing.T) {
	h := NewHub()
	a, closeA, _ := h.Subscribe("ann")
	b, closeB, _ := h.Subscribe("ben")
	defer closeA()
	defer closeB()
	h.Publish("ann", Event{Type: "notification", Kind: "chat_message"})
	select {
	case e := <-a.C:
		if e.Kind != "chat_message" {
			t.Errorf("got %+v", e)
		}
	default:
		t.Fatal("ann got nothing")
	}
	select {
	case e := <-b.C:
		t.Fatalf("ben received ann's event: %+v", e)
	default:
	}
	h.Publish("nobody", Event{Type: "notification"}) // no streams: nothing happens
}

func TestHubCapsStreamsPerPersonAndFreesTheSlot(t *testing.T) {
	h := NewHub()
	var closers []func()
	for i := 0; i < MaxPerPerson; i++ {
		_, c, err := h.Subscribe("ann")
		if err != nil {
			t.Fatal(err)
		}
		closers = append(closers, c)
	}
	if _, _, err := h.Subscribe("ann"); err != ErrTooManyStreams {
		t.Fatalf("the extra stream: %v", err)
	}
	if _, c, err := h.Subscribe("ben"); err != nil { // another person is not affected
		t.Fatal(err)
	} else {
		defer c()
	}
	closers[0]()
	closers[0]() // closing twice is harmless
	if _, c, err := h.Subscribe("ann"); err != nil {
		t.Fatalf("a freed slot was not reusable: %v", err)
	} else {
		c()
	}
	for _, c := range closers {
		c()
	}
	if n := h.Streams(); n != 1 { // ben's
		t.Errorf("streams left: %d", n)
	}
}

func TestSlowReaderNeverBlocksPublishAndIsToldToResync(t *testing.T) {
	h := NewHub()
	s, closeS, _ := h.Subscribe("ann")
	defer closeS()
	for i := 0; i < bufferSize+5; i++ {
		h.Publish("ann", Event{Type: "notification"}) // would block forever if Publish waited for the reader
	}
	if len(s.C) != bufferSize {
		t.Errorf("buffer holds %d", len(s.C))
	}
	if !s.TakeMissed() || s.TakeMissed() {
		t.Error("missed must be reported exactly once")
	}
}

func TestClosedHubEndsStreamsAndRefusesNewOnes(t *testing.T) {
	h := NewHub()
	_, closeS, _ := h.Subscribe("ann")
	defer closeS()
	select {
	case <-h.Done():
		t.Fatal("done before Close")
	default:
	}
	h.Close()
	h.Close() // twice is harmless
	select {
	case <-h.Done():
	default:
		t.Fatal("Close did not signal Done")
	}
	if _, _, err := h.Subscribe("ben"); err != ErrClosed {
		t.Errorf("subscribe after close: %v", err)
	}
}
