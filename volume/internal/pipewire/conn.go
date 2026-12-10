package pipewire

import (
	"encoding/binary"
	"io"
)

// conn reads and writes native protocol messages:
// a 16-byte header {id, opcode<<24 | size, seq, n_fds}, then a POD Struct.
type conn struct {
	rw  io.ReadWriter
	seq uint32
	err error // first write error: later sends are skipped
}

func (c *conn) send(id, opcode uint32, fields ...[]byte) {
	if c.err != nil {
		return
	}
	body := podStruct(fields...)
	msg := binary.LittleEndian.AppendUint32(nil, id)
	msg = binary.LittleEndian.AppendUint32(msg, opcode<<24|uint32(len(body)))
	msg = binary.LittleEndian.AppendUint32(msg, c.seq)
	msg = binary.LittleEndian.AppendUint32(msg, 0) // n_fds
	c.seq++
	_, c.err = c.rw.Write(append(msg, body...))
}

// bind asks the registry for global as our proxy id.
func (c *conn) bind(global uint32, typ string, id uint32) {
	c.send(registryID, registryBind, podInt(global), podString(typ), podInt(3), podInt(id))
}

// recv returns the next message's Struct fields. Anything after the Struct,
// like the footer newer servers append, is dropped.
func (c *conn) recv() (id, opcode uint32, fields []pod, err error) {
	var hdr [16]byte
	if _, err := io.ReadFull(c.rw, hdr[:]); err != nil {
		return 0, 0, nil, err
	}
	id = binary.LittleEndian.Uint32(hdr[0:])
	size := binary.LittleEndian.Uint32(hdr[4:])
	body := make([]byte, size&0xffffff)
	if _, err := io.ReadFull(c.rw, body); err != nil {
		return 0, 0, nil, err
	}
	msg, _, _ := nextPod(body)
	return id, size >> 24, msg.fields(), nil
}
