package spool

import (
	"encoding/binary"
	"io"
	"slices"
)

// Position identifies the inclusive time boundary of a timestamped input.
// A batch and its input positions must survive a crash together, including
// when the entire batch has since been acknowledged or evicted.
type Position struct {
	Source   [32]byte
	UnixNano int64
	Seen     uint64
}

// A Docker service has at most a serving instance and its replacement on
// this node. Keep a bounded history for recent instances and both streams.
const maxPositions = 32
const positionedFormat = "CNSPOOL2"

func (s *Spool) Position(source [32]byte) (Position, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.usable() {
		return Position{}, ErrStorage
	}
	for _, p := range s.current.positions {
		if p.Source == source {
			return p, nil
		}
	}
	return Position{Source: source}, nil
}

func (p Position) valid() bool {
	return p.Source != ([32]byte{}) && p.UnixNano > 0 && p.Seen != 0
}

func (s *snapshot) updatePositions(positions []Position) error {
	if len(positions) == 0 {
		return nil
	}
	if len(positions) > maxPositions {
		return ErrEntry
	}
	s.header.Format = [len(format)]byte([]byte(positionedFormat))
	s.positions = slices.Clone(s.positions)
	for _, p := range positions {
		if !p.valid() {
			return ErrEntry
		}
		s.positions = slices.DeleteFunc(s.positions, func(old Position) bool { return p.Source == old.Source })
		s.positions = append(s.positions, p)
	}
	if len(s.positions) > maxPositions {
		s.positions = s.positions[len(s.positions)-maxPositions:]
	}
	return nil
}

func (s snapshot) positionBytes() int {
	if len(s.positions) == 0 {
		return 0
	}
	return 1 + binary.Size(s.positions)
}

func (s *snapshot) readPositions(reader io.Reader) error {
	var count uint8
	if err := binary.Read(reader, binary.BigEndian, &count); err != nil || count == 0 || count > maxPositions {
		return ErrStorage
	}
	s.positions = make([]Position, count)
	if err := binary.Read(reader, binary.BigEndian, s.positions); err != nil {
		return ErrStorage
	}
	for _, p := range s.positions {
		if !p.valid() {
			return ErrStorage
		}
	}
	return nil
}
