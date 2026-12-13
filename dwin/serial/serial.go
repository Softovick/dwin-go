// Package serial provides a host serial transport for the dwin client.
//
// It is a separate package so that the core `dwin` package stays free of the
// go.bug.st/serial dependency and can be imported by TinyGo for bare-metal targets,
// where the caller implements dwin.Transport over machine.UART instead.
package serial

import (
	"fmt"
	"time"

	"go.bug.st/serial"
)

// SerialTransport is a pyserial-equivalent wrapper over go.bug.st/serial.
type Transport struct {
	port serial.Port
}

// OpenSerial opens a UART, e.g. OpenSerial("/dev/ttyUSB0", 115200).
func Open(name string, baud int) (*Transport, error) {
	p, err := serial.Open(name, &serial.Mode{BaudRate: baud})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	if err := p.SetReadTimeout(10 * time.Millisecond); err != nil {
		_ = p.Close()
		return nil, err
	}
	return &Transport{port: p}, nil
}

func (s *Transport) Write(p []byte) (int, error) { return s.port.Write(p) }
func (s *Transport) Read(p []byte) (int, error)  { return s.port.Read(p) }

func (s *Transport) ResetInput() error {
	return s.port.ResetInputBuffer()
}

func (s *Transport) SetReadTimeout(d time.Duration) error {
	return s.port.SetReadTimeout(d)
}

func (s *Transport) Close() error { return s.port.Close() }
