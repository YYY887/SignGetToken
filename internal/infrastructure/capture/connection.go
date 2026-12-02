package capture

import (
	"bufio"
	"net"
	"sync"
)

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

type completionConn struct {
	net.Conn
	done      chan struct{}
	once      sync.Once
	completed func()
}

func (c *completionConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.completed(); close(c.done) })
	return err
}

type singleListener struct {
	conn     *completionConn
	accepted bool
}

func (l *singleListener) Accept() (net.Conn, error) {
	if !l.accepted {
		l.accepted = true
		return l.conn, nil
	}
	<-l.conn.done
	return nil, net.ErrClosed
}

func (l *singleListener) Close() error   { return l.conn.Close() }
func (l *singleListener) Addr() net.Addr { return l.conn.LocalAddr() }
