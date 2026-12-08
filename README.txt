s5e99x5-dlexec

A small, dependency-free Go tool that lets you run baremetal binaries at
EL1. Main target as of now is s5e9945 (in particular, the S24). Should
be applicable on s5e9955 and such, hopefully, up to the nov 2026 patches.

Developed against bit 18 EUX (S921BXXSIEZJ1) firmware for s24

Layout is as follows:
  main.go - command-line interface;
  usb.go - usbfs stuff;
  session.go - the loke session with handshake, PIT, request/reply;
  transfer.go - arbitrary memory read and write;
  exploit.go - forged CONTEXT_RESTORE frame and the MMU-off boot chain;
  offsets.go - all s5e9945-specific addresses;

Building:
  go build -o dlexec .
  make -C payload

Massive credits to Gabriel's work at https://github.com/Gabriel2392/SVE-2026-3546,
as this is based on his fn-ptr primitive. The whole chain doesn't work on
9945 however, as writing on page entries or jumping straight to the payload (noexec
probably?) instakills the device. LK text is also BTI-guarded, so jumping to the
middle of a function is not exactly viable. Returns also are protected with B-key
PA.

Chain is CONTEXT_RESTORE (eret) -> clean_dcache_all -> ldp/br -> mmu_disable -> payload

Use:
Put the device in download mode (duh), run the tooling with sudo.

  # jump to a payload that resets
  sudo ./dlexec -yes boot payload/reset.bin

  # jump to a payload that writes to the framebuffer
  sudo ./dlexec -yes boot payload/fbpaint.bin

  # read 256 bytes of LK
  sudo ./dlexec read 0xf4800000 0x100

  # write 8 bytes somewhere in dram
  sudo ./dlexec -yes write 0xe0000000 deadbeefcafebabe

Flags'd be:
-part <name> picks the invoke partition (default is UL_KEYS),
-trace prints raw packets,
-yes confirms the action

This can definitely be expanded to fusing key2. payload is jumped to bypassing
the CM_OTP_SW_BLOCK, so you can even do it all from the payload. Viewer discretion
is advised. You're fully liable for whatever you do to your device, make sure you
know how the code works before executing anything. Please don't just blindly vibecode
on top of this, you will brick your device :P
