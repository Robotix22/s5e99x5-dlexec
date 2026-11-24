// SPDX-License-Identifier: GPL-2.0-only
// Copyright (C) 2026 Ivaylo Ivanov <ivo.ivanov.ivanov1@gmail.com>

// TODO: docs

package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func usage() {
	fmt.Fprint(os.Stderr, `dlexec - EL1 code execution from loke

usage:
  dlexec [flags] boot  <payload.bin>     stage a payload at the output buffer and
                                         run it at EL1 with the MMU off
  dlexec [flags] read  <addr> <len>      read device memory (hexdump)
  dlexec [flags] write <addr> <hexbytes> write bytes to device memory

flags:
  -part <name>   invoke partition used to route writes (default UL_KEYS)
  -yes           confirm actions that execute code or modify memory
  -trace         print raw Odin request/reply packets

run as root;
`)
}

func main() {
	part := "UL_KEYS"
	yes := false
	trace := false

	args := os.Args[1:]
	var positional []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-part" && i+1 < len(args):
			i++
			part = args[i]
		case args[i] == "-yes":
			yes = true
		case args[i] == "-trace":
			trace = true
		case args[i] == "-h" || args[i] == "--help":
			usage()
			return
		case strings.HasPrefix(args[i], "-"):
			fatalf("unknown flag %q", args[i])
		default:
			positional = append(positional, args[i])
		}
	}
	if len(positional) == 0 {
		usage()
		os.Exit(2)
	}

	dev, err := openDevice(usbVendor, usbProduct)
	if err != nil {
		fatalf("%v", err)
	}
	defer dev.close()

	s := &session{dev: dev, trace: trace}
	if err := s.open(part); err != nil {
		fatalf("session: %v", err)
	}

	switch cmd, rest := positional[0], positional[1:]; cmd {
	case "boot":
		runBoot(s, rest, yes)
	case "read":
		runRead(s, rest)
	case "write":
		runWrite(s, rest, yes)
	default:
		fatalf("unknown command %q", cmd)
	}
}

func runBoot(s *session, args []string, yes bool) {
	if len(args) != 1 {
		fatalf("boot: expected a payload file")
	}
	if !yes {
		fatalf("boot runs code on the device; pass -yes to confirm")
	}
	payload, err := os.ReadFile(args[0])
	if err != nil {
		fatalf("%v", err)
	}
	fmt.Printf("[boot] payload %s (%d bytes) -> entry %#x (MMU off)\n", args[0], len(payload), uint64(payloadBase))
	state, err := s.bootPayload(payload)
	if err != nil {
		fatalf("%v", err)
	}
	fmt.Printf("[boot] device state after trigger: %s\n", state)
	switch state {
	case "REBOOT":
		fmt.Println("[boot]   the payload ran and reset the SoC (or faulted into a reset).")
	case "FREEZE":
		fmt.Println("[boot]   the payload ran and is holding (e.g. spin loop) -- check the screen.")
	case "ALIVE":
		fmt.Println("[boot]   device still answering -> the chain did not take; re-check offsets.")
	}
}

func runRead(s *session, args []string) {
	if len(args) != 2 {
		fatalf("read: expected <addr> <len>")
	}
	addr := parseUint(args[0])
	n := int(parseUint(args[1]))
	data, err := s.readMem(addr, n)
	if err != nil {
		fmt.Printf("[read] stopped after %#x bytes: %v\n", len(data), err)
	}
	hexdump(addr, data)
}

func runWrite(s *session, args []string, yes bool) {
	if len(args) != 2 {
		fatalf("write: expected <addr> <hexbytes>")
	}
	if !yes {
		fatalf("write modifies device memory; pass -yes to confirm")
	}
	addr := parseUint(args[0])
	data, err := hex.DecodeString(strings.ReplaceAll(strings.TrimPrefix(args[1], "0x"), " ", ""))
	if err != nil {
		fatalf("bad hex: %v", err)
	}
	if err := s.enterCompressed(); err != nil {
		fatalf("%v", err)
	}
	if _, err := s.writeMem(0, addr, data); err != nil {
		fatalf("%v", err)
	}
	fmt.Printf("[write] %d bytes -> %#x\n", len(data), addr)
}

func hexdump(base uint64, data []byte) {
	for off := 0; off < len(data); off += 16 {
		end := off + 16
		if end > len(data) {
			end = len(data)
		}
		fmt.Printf("%08x  %-32x  %s\n", base+uint64(off), data[off:end], ascii(data[off:end]))
	}
}

func ascii(b []byte) string {
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 0x20 && c < 0x7f {
			out[i] = c
		} else {
			out[i] = '.'
		}
	}
	return string(out)
}

func parseUint(s string) uint64 {
	v, err := strconv.ParseUint(s, 0, 64)
	if err != nil {
		fatalf("bad number %q: %v", s, err)
	}
	return v
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "dlexec: "+format+"\n", a...)
	os.Exit(1)
}
