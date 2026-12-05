//go:build linux

package connectip

import (
	"context"
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// NativeDevice owns a nonblocking TUN descriptor. Closing it is safe after
// Bridge returns; packet I/O observes cancellation even when no packets arrive.
type NativeDevice struct{ file *os.File }

// AdoptTUN wraps an owned descriptor from a native VPN service.
func AdoptTUN(file *os.File) (*NativeDevice, error) {
	if file == nil {
		return nil, errors.New("TUN file is required")
	}
	if err := unix.SetNonblock(int(file.Fd()), true); err != nil {
		return nil, err
	}
	return &NativeDevice{file: file}, nil
}

// OpenTUN creates or attaches to a named Linux TUN interface. The operator
// configures its addresses and routes independently.
func OpenTUN(name string) (*NativeDevice, error) {
	request, err := unix.NewIfreq(name)
	if err != nil {
		return nil, err
	}
	request.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, request); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return &NativeDevice{file: os.NewFile(uintptr(fd), name)}, nil
}

func (d *NativeDevice) Close() error { return d.file.Close() }

func (d *NativeDevice) ReadPacket(ctx context.Context, buffer []byte) (int, error) {
	fd := int(d.file.Fd())
	for {
		if err := packetReady(ctx, fd, unix.POLLIN); err != nil {
			return 0, err
		}
		n, err := unix.Read(fd, buffer)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		}
		if n == 0 && err == nil {
			return 0, errors.New("TUN interface closed")
		}
		return n, err
	}
}

func (d *NativeDevice) WritePacket(ctx context.Context, packet []byte) error {
	fd := int(d.file.Fd())
	for {
		if err := packetReady(ctx, fd, unix.POLLOUT); err != nil {
			return err
		}
		n, err := unix.Write(fd, packet)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n != len(packet) {
			return errors.New("incomplete TUN packet write")
		}
		return nil
	}
}

func packetReady(ctx context.Context, fd int, events int16) error {
	poll := []unix.PollFd{{Fd: int32(fd), Events: events}}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := unix.Poll(poll, 100)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if poll[0].Revents&events != 0 {
			return nil
		}
		return errors.New("TUN descriptor is unavailable")
	}
}
