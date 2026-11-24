// SPDX-License-Identifier: GPL-2.0-only
// Copyright (C) 2026 Ivaylo Ivanov <ivo.ivanov.ivanov1@gmail.com>

package main

import (
	"encoding/binary"
	"fmt"
	"time"
)

const defaultTimeout = 15 * time.Second

// partition identifies a flashable target by its PIT device type and id.
type partition struct {
	devType uint32
	id      uint32
}

type session struct {
	dev     *usbDevice
	pit     []byte
	scratch partition // used to advance the write cursor
	invoke  partition // whose transfer completion lands the data
	trace   bool
}

// builds a 256-word loke req, little-endian
func packet(op, sub int, args ...uint32) []byte {
	buf := make([]byte, 256*4)
	binary.LittleEndian.PutUint32(buf[0:], uint32(op))
	binary.LittleEndian.PutUint32(buf[4:], uint32(sub))
	for i, a := range args {
		binary.LittleEndian.PutUint32(buf[8+i*4:], a)
	}
	return buf
}

// send a request and return the device's ret value
func (s *session) cmd(op, sub int, args ...uint32) (uint32, error) {
	return s.cmdTimeout(defaultTimeout, op, sub, args...)
}

func (s *session) cmdTimeout(timeout time.Duration, op, sub int, args ...uint32) (uint32, error) {
	if s.trace {
		fmt.Printf("    -> %d/%d %v\n", op, sub, args)
	}
	if err := s.dev.out(packet(op, sub, args...), timeout); err != nil {
		return 0, err
	}
	reply, err := s.dev.in(8, timeout)
	if err != nil {
		return 0, err
	}
	req := binary.LittleEndian.Uint32(reply[0:])
	ret := binary.LittleEndian.Uint32(reply[4:])
	if s.trace {
		fmt.Printf("    <- req=%#x ret=%#x\n", req, ret)
	}
	if req != uint32(op) {
		return ret, fmt.Errorf("reply mismatch: sent %d/%d got req=%#x ret=%#x", op, sub, req, ret)
	}
	return ret, nil
}

func (s *session) handshake() error {
	if err := s.dev.out([]byte("ODIN"), defaultTimeout); err != nil {
		return err
	}
	reply, err := s.dev.in(4, defaultTimeout)
	if err != nil {
		return err
	}
	if string(reply) != "LOKE" {
		return fmt.Errorf("handshake: got %q", reply)
	}
	proto, err := s.cmd(opSession, 0)
	if err != nil {
		return err
	}
	fmt.Printf("[ok] ODIN->LOKE, proto=%#x\n", proto)
	return nil
}

// start of the session, so handshake, opsess, read the PIT, set
// the USB block size, and resolve the scratch/invoke partitions.
func (s *session) open(invokeName string) error {
	if err := s.handshake(); err != nil {
		return err
	}
	if _, err := s.cmd(opSession, 2, 0x7fffffff); err != nil {
		return fmt.Errorf("begin session: %w", err)
	}
	if err := s.readPIT(); err != nil {
		return err
	}
	if _, err := s.cmd(opSession, 5, 8); err != nil {
		return err
	}
	var err error
	if s.scratch, err = s.part("UL_KEYS"); err != nil {
		return err
	}
	if s.invoke, err = s.part(invokeName); err != nil {
		return err
	}
	fmt.Printf("[ok] session up: %d partitions, invoke=%s\n", s.partCount(), invokeName)
	return nil
}

func (s *session) readPIT() error {
	size, err := s.cmd(opPit, 1)
	if err != nil {
		return err
	}
	if size < 0x1c || size > 0x4000 {
		return fmt.Errorf("implausible PIT size %#x", size)
	}
	pit := make([]byte, 0, size)
	for i := 0; uint32(len(pit)) < size; i++ {
		if err := s.dev.out(packet(opPit, 2, uint32(i)), defaultTimeout); err != nil {
			return err
		}
		chunk := int(size) - len(pit)
		if chunk > 500 {
			chunk = 500
		}
		buf, err := s.dev.in(chunk, defaultTimeout)
		if err != nil {
			return err
		}
		pit = append(pit, buf...)
	}
	if binary.LittleEndian.Uint32(pit) != 0x12349876 {
		return fmt.Errorf("bad PIT magic")
	}
	s.pit = pit
	return nil
}

func (s *session) partCount() int {
	return int(binary.LittleEndian.Uint32(s.pit[4:]))
}

// look up part table in PIT
func (s *session) part(name string) (partition, error) {
	for i := 0; i < s.partCount(); i++ {
		ent := s.pit[0x1c+i*0x84:]
		raw := ent[0x24:0x44]
		end := 0
		for end < len(raw) && raw[end] != 0 {
			end++
		}
		if string(raw[:end]) == name {
			return partition{
				devType: binary.LittleEndian.Uint32(ent[4:]),
				id:      binary.LittleEndian.Uint32(ent[8:]),
			}, nil
		}
	}
	return partition{}, fmt.Errorf("partition %q not found", name)
}
