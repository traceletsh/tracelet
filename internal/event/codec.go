package event

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Encoders and decoders are expensive to create and safe for concurrent use, so one of each
// serves the process.
var (
	encoder = sync.OnceValue(func() *zstd.Encoder {
		e, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
		if err != nil {
			panic(err)
		}
		return e
	})
	decoder = sync.OnceValue(func() *zstd.Decoder {
		d, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(0))
		if err != nil {
			panic(err)
		}
		return d
	})
)

// formatVersion leads every stored payload, so a later change to the event's fields can tell old
// payloads from new ones. Payloads stored before it existed start with zstd's frame magic and
// are read as version 1.
const formatVersion byte = 1

var zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}

// Encode serializes an event for storage: the format version, then JSON compressed with zstd.
func Encode(e *Event) ([]byte, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	return encoder().EncodeAll(b, []byte{formatVersion}), nil
}

func Decode(b []byte) (*Event, error) {
	switch {
	case bytes.HasPrefix(b, zstdMagic):
	case len(b) > 0 && b[0] == formatVersion:
		b = b[1:]
	case len(b) > 0:
		return nil, fmt.Errorf("stored event has unknown format version %d", b[0])
	}
	raw, err := decoder().DecodeAll(b, nil)
	if err != nil {
		return nil, err
	}
	var e Event
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

// FromQueue reads an event an intake queued in this model, as JSON, for the project and time
// the queue recorded.
func FromQueue(payload []byte, projectID int64, received time.Time) (*Event, error) {
	var e Event
	if err := json.Unmarshal(payload, &e); err != nil {
		return nil, err
	}
	e.ProjectID, e.Received = projectID, received.UTC()
	return &e, nil
}
