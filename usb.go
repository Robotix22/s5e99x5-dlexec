// SPDX-License-Identifier: GPL-2.0-only
// Copyright (C) 2026 Ivaylo Ivanov <ivo.ivanov.ivanov1@gmail.com>

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	usbdevfsClaimIntf = 0x8004550f
	usbdevfsBulk      = 0xc0185502
	usbdevfsIoctl     = 0xc0105512
	usbdevfsDisconnet = 0x5516
)

type bulkTransfer struct {
	ep      uint32
	len     uint32
	timeout uint32
	_       uint32
	data    uint64
}

type disconnectIoctl struct {
	ifno      int32
	ioctlCode int32
	data      uint64
}

type usbDevice struct {
	fd int
}

func openDevice(vendor, product uint16) (*usbDevice, error) {
	nodes, err := filepath.Glob("/dev/bus/usb/*/*")
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		fd, err := syscall.Open(node, syscall.O_RDWR, 0)
		if err != nil {
			continue
		}
		var desc [18]byte
		if n, err := syscall.Read(fd, desc[:]); err != nil || n < 12 {
			syscall.Close(fd)
			continue
		}
		v := uint16(desc[8]) | uint16(desc[9])<<8
		p := uint16(desc[10]) | uint16(desc[11])<<8
		if v != vendor || p != product {
			syscall.Close(fd)
			continue
		}
		dev := &usbDevice{fd: fd}
		dev.detachKernelDriver(usbIface)
		if err := dev.ioctlPtr(usbdevfsClaimIntf, unsafe.Pointer(&[1]uint32{usbIface})); err != nil {
			syscall.Close(fd)
			return nil, fmt.Errorf("claim interface: %w", err)
		}
		return dev, nil
	}
	return nil, errors.New("device not found (is it in download mode?)")
}

func (d *usbDevice) close() {
	if d.fd >= 0 {
		syscall.Close(d.fd)
		d.fd = -1
	}
}

func (d *usbDevice) detachKernelDriver(iface int32) {
	cmd := disconnectIoctl{ifno: iface, ioctlCode: usbdevfsDisconnet}
	d.ioctlPtr(usbdevfsIoctl, unsafe.Pointer(&cmd)) // best effort
}

func (d *usbDevice) ioctlPtr(request uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), request, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

const bulkChunk = 64 * 1024

func (d *usbDevice) bulk(ep byte, buf []byte, timeout time.Duration) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	total := 0
	for off := 0; off < len(buf); off += bulkChunk {
		end := off + bulkChunk
		if end > len(buf) {
			end = len(buf)
		}
		sub := buf[off:end]
		bt := bulkTransfer{
			ep:      uint32(ep),
			len:     uint32(len(sub)),
			timeout: uint32(timeout.Milliseconds()),
			data:    uint64(uintptr(unsafe.Pointer(&sub[0]))),
		}
		r1, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), usbdevfsBulk, uintptr(unsafe.Pointer(&bt)))
		runtime.KeepAlive(buf)
		if errno != 0 {
			return total, errno
		}
		total += int(r1)
		if int(r1) < len(sub) {
			break // short transfer: device gave us fewer bytes, stop
		}
	}
	return total, nil
}

func (d *usbDevice) out(data []byte, timeout time.Duration) error {
	n, err := d.bulk(usbEpOut, data, timeout)
	if err != nil {
		return err
	}
	if n != len(data) {
		return fmt.Errorf("short write %d/%d", n, len(data))
	}
	return nil
}

func (d *usbDevice) in(size int, timeout time.Duration) ([]byte, error) {
	buf := make([]byte, size)
	n, err := d.bulk(usbEpIn, buf, timeout)
	if err != nil {
		return nil, err
	}
	if n != size {
		return nil, fmt.Errorf("short read %#x/%#x", n, size)
	}
	return buf, nil
}

// classifying state by whatever happens, not greatly done but whatever
//
//	"ALIVE"  - still answering (err == nil)
//	"REBOOT" - re-enumerated / vanished (ENODEV, EIO)
//	"FREEZE" - enumerated, not responding (ETIMEDOUT, whatever else)
func linkState(err error) string {
	if err == nil {
		return "ALIVE"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENODEV, syscall.EIO, syscall.ESHUTDOWN:
			return "REBOOT"
		}
	}
	return "FREEZE"
}
