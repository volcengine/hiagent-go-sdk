package stream

import (
	"bufio"
	"io"
	"strings"
)

// Frame is a single Server-Sent Events frame.
type Frame struct {
	Event string
	Data  string
	ID    string
}

// Decoder reads text/event-stream frames.
type Decoder struct {
	reader *bufio.Reader
}

func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{reader: bufio.NewReader(r)}
}

func (d *Decoder) Next() (Frame, error) {
	var frame Frame
	var data []string
	for {
		line, err := d.reader.ReadString('\n')
		if err != nil {
			if err == io.EOF && (frame.Event != "" || len(data) > 0) {
				frame.Data = strings.Join(data, "\n")
				return frame, nil
			}
			return Frame{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if frame.Event == "" && len(data) == 0 {
				frame.ID = ""
				continue
			}
			frame.Data = strings.Join(data, "\n")
			return frame, nil
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			frame.Event = value
		case "data":
			data = append(data, value)
		case "id":
			if !strings.ContainsRune(value, '\x00') {
				frame.ID = value
			}
		}
	}
}
