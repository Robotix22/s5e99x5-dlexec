// SPDX-License-Identifier: GPL-2.0-only
// Copyright (C) 2026 Ivaylo Ivanov <ivo.ivanov.ivanov1@gmail.com>

package main

import (
	"encoding/binary"
	"fmt"
	"time"
)

func u32(v uint64) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, uint32(v))
	return b
}

func u64(v uint64) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, v)
	return b
}

func u48(v uint64) []byte { return u64(v)[:6] }

func blockHeader(length int) uint32 { return uint32(length) | 0x80000000 }

func (s *session) putBlock(declLen int, dst partition, final uint32) error {
	raw := append(u32(uint64(blockHeader(declLen))), 0, 0, 0, 0) // 8 bytes
	if _, err := s.cmd(opXmit, 6, uint32(len(raw))); err != nil {
		return err
	}
	for off := 0; off < len(raw); off += 8 {
		if err := s.dev.out(raw[off:off+8], defaultTimeout); err != nil {
			return err
		}
		if _, err := s.dev.in(8, defaultTimeout); err != nil {
			return err
		}
	}
	_, err := s.cmd(opXmit, 7, 0, uint32(len(raw)), 0, dst.devType, dst.id, final)
	return err
}

// walk advances the worker byte cursor by span bytes using scratch blocks
func (s *session) walk(span int) error {
	for done := 0; done < span; {
		step := walkStep
		if rem := span - done; rem < step {
			step = rem
		}
		if err := s.putBlock(step, s.scratch, 0); err != nil {
			return err
		}
		done += step
	}
	return nil
}

// bigTransfer runs one gated big-buffer transfer. The begin size (> cpdnThreshold)
// routes the USB data into the output buffer; `layout` places bytes in the first
// 1 MiB chunk. decompressed length 8 at completion means only block 0 is applied
func (s *session) bigTransfer(size int, dst partition, layout map[int][]byte, final uint32) error {
	if _, err := s.cmd(opSession, 5, bigBlock); err != nil {
		return err
	}
	if _, err := s.cmdTimeout(60*time.Second, opXmit, 6, uint32(size)); err != nil {
		return err
	}
	first := make([]byte, bigBlock)
	for off, b := range layout {
		if off+len(b) > bigBlock {
			return fmt.Errorf("layout item at %#x overflows first chunk", off)
		}
		copy(first[off:], b)
	}
	zeros := make([]byte, bigBlock)
	for sent := 0; sent < size; sent += bigBlock {
		chunk := zeros
		if sent == 0 {
			chunk = first
		}
		if err := s.dev.out(chunk, defaultTimeout); err != nil {
			return err
		}
		if _, err := s.dev.in(8, defaultTimeout); err != nil {
			return err
		}
	}
	_, err := s.cmd(opXmit, 7, 0, 8, 0, dst.devType, dst.id, final)
	return err
}

// writes data to absolute address addr. cursor is the current worker
// byte position, writes must be issued in ascending address order within an
// enter-compressed session. returns the new cursor position. slop but works
func (s *session) writeMem(cursor int, addr uint64, data []byte) (int, error) {
	target := int(addr - outBase)
	if target > cursor {
		if _, err := s.cmd(opSession, 5, 8); err != nil {
			return cursor, err
		}
		if err := s.walk(target - cursor); err != nil {
			return cursor, err
		}
	}
	hdr := append(u32(uint64(blockHeader(len(data)))), data...)
	time.Sleep(2 * time.Second)
	if err := s.bigTransfer(bigBegin, s.invoke, map[int][]byte{0: hdr}, 0); err != nil {
		return cursor, err
	}
	return target + len(data), nil
}

func (s *session) enterCompressed() error {
	if _, err := s.cmd(opXmit, 0); err != nil {
		return err
	}
	if _, err := s.cmd(opSession, 5, 8); err != nil {
		return err
	}
	if _, err := s.cmd(opXmit, 5); err != nil {
		return err
	}
	return s.resetCursor()
}

// resetCursor zeroes the worker byte cursor without a real partition write.
func (s *session) resetCursor() error {
	if _, err := s.cmd(opSession, 5, 8); err != nil {
		return err
	}
	return s.putBlock(8, s.scratch, 1)
}

func (s *session) readMem(addr uint64, n int) ([]byte, error) {
	if err := s.enterCompressed(); err != nil {
		return nil, err
	}

	if _, err := s.writeMem(0, pitPtr, u48(addr)); err != nil {
		return nil, err
	}
	if err := s.resetCursor(); err != nil {
		return nil, err
	}
	time.Sleep(3 * time.Second)
	if _, err := s.writeMem(0, commandMode, u32(1)); err != nil {
		return nil, err
	}
	time.Sleep(2500 * time.Millisecond)

	out := make([]byte, 0, n)
	for i := 0; len(out) < n; i++ {
		if err := s.dev.out(packet(opPit, 2, uint32(i)), defaultTimeout); err != nil {
			return out, err
		}
		buf, err := s.dev.in(500, 6*time.Second)
		if err != nil {
			return out, err
		}
		out = append(out, buf...)
	}
	return out[:n], nil
}
