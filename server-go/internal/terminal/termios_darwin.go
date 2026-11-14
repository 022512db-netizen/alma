package terminal

import "golang.org/x/sys/unix"

// setTermios gives the PTY node-pty's termios (src/unix/pty.cc).
func setTermios(fd int) {
	t := &unix.Termios{
		Iflag:  unix.ICRNL | unix.IXON | unix.IXANY | unix.IMAXBEL | unix.BRKINT | unix.IUTF8,
		Oflag:  unix.OPOST | unix.ONLCR,
		Cflag:  unix.CREAD | unix.CS8 | unix.HUPCL,
		Lflag:  unix.ICANON | unix.ISIG | unix.IEXTEN | unix.ECHO | unix.ECHOE | unix.ECHOK | unix.ECHOKE | unix.ECHOCTL,
		Ispeed: unix.B38400,
		Ospeed: unix.B38400,
	}
	cc := &t.Cc
	cc[unix.VEOF] = 4
	cc[unix.VEOL] = 0xff
	cc[unix.VEOL2] = 0xff
	cc[unix.VERASE] = 0x7f
	cc[unix.VWERASE] = 23
	cc[unix.VKILL] = 21
	cc[unix.VREPRINT] = 18
	cc[unix.VINTR] = 3
	cc[unix.VQUIT] = 0x1c
	cc[unix.VSUSP] = 26
	cc[unix.VSTART] = 17
	cc[unix.VSTOP] = 19
	cc[unix.VLNEXT] = 22
	cc[unix.VDISCARD] = 15
	cc[unix.VMIN] = 1
	cc[unix.VTIME] = 0
	cc[unix.VDSUSP] = 25
	cc[unix.VSTATUS] = 20
	_ = unix.IoctlSetTermios(fd, unix.TIOCSETA, t)
}
