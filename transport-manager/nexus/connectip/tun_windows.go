//go:build windows

package connectip

import (
	"context"
	"errors"
	"io"

	"golang.zx2c4.com/wireguard/tun"
)

type wintunDevice struct {
	dev tun.Device
}

// OpenWintun creates a Wintun virtual adapter and exposes it as a PacketDevice.
// Requires Administrator / LocalSystem privileges (Windows Service).
func OpenWintun(name string, mtu int) (io.ReadWriteCloser, error) {
	if mtu <= 0 {
		mtu = 1280
	}
	dev, err := tun.CreateTUN(name, mtu)
	if err != nil {
		return nil, err
	}
	return &wintunDevice{dev: dev}, nil
}

// OpenWintunPacketDevice creates a Wintun adapter implementing PacketDevice + io.Closer.
func OpenWintunPacketDevice(name string, mtu int) (interface {
	PacketDevice
	io.Closer
}, error) {
	if mtu <= 0 {
		mtu = 1280
	}
	dev, err := tun.CreateTUN(name, mtu)
	if err != nil {
		return nil, err
	}
	return &wintunDevice{dev: dev}, nil
}

func (d *wintunDevice) Read(p []byte) (int, error) {
	return d.ReadPacket(context.Background(), p)
}

func (d *wintunDevice) Write(p []byte) (int, error) {
	if err := d.WritePacket(context.Background(), p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (d *wintunDevice) ReadPacket(ctx context.Context, p []byte) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	bufs := [][]byte{p}
	sizes := []int{0}
	n, err := d.dev.Read(bufs, sizes, 0)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, errors.New("wintun read returned 0 packets")
	}
	return sizes[0], nil
}

func (d *wintunDevice) WritePacket(ctx context.Context, p []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := d.dev.Write([][]byte{p}, 0)
	return err
}

func (d *wintunDevice) Close() error {
	return d.dev.Close()
}
