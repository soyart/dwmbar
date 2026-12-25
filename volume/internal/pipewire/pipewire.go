// Package pipewire follows the default sink's volume over PipeWire's native
// protocol, without libpipewire. It speaks only the few messages needed.
// See src/modules/module-protocol-native/protocol-native.c in PipeWire's source.
package pipewire

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
)

// Sink is the default sink's volume.
type Sink struct {
	Volume float64 // average of the channels' volumes, linear: 1 is 100%
	Muted  bool
}

const (
	coreID     = 0 // fixed proxy ids
	clientID   = 1
	registryID = 2
	metadataID = 3 // first id we pick ourselves

	coreHello, corePong, coreGetRegistry, coreDestroy = 1, 3, 5, 7 // methods
	coreEventPing, coreEventError                     = 2, 3       // events
	clientUpdateProperties                            = 2
	registryBind                                      = 1
	registryEventGlobal, registryEventGlobalRemove    = 0, 1
	nodeSubscribeParams                               = 1
	nodeEventParam                                    = 1
	metadataEventProperty                             = 0

	typeNode     = "PipeWire:Interface:Node"
	typeMetadata = "PipeWire:Interface:Metadata"

	paramProps         = 2       // SPA_PARAM_Props
	propMute           = 0x10004 // SPA_PROP_mute: Bool
	propChannelVolumes = 0x10008 // SPA_PROP_channelVolumes: Array of Float, linear
)

// WatchDefaultSink connects to PipeWire and calls fn with the default sink's
// volume now and on every change. Errors that leave the connection usable,
// like no default sink, go to fn too.
//
// It returns nil once ctx is done, or the error that ended the connection.
// The server pushes every change and a dead server closes the socket, so
// there is no heartbeat.
func WatchDefaultSink(ctx context.Context, fn func(Sink, error)) error {
	nc, err := dial()
	if err != nil {
		return err
	}
	defer nc.Close()
	// Reads block, so closing the connection is how ctx stops them.
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()

	c := &conn{rw: nc}
	c.send(coreID, coreHello, podInt(4)) // PW_VERSION_CORE
	c.send(clientID, clientUpdateProperties, podDict(
		"application.name", "dwmbar",
		"application.process.id", strconv.Itoa(os.Getpid()),
	))
	c.send(coreID, coreGetRegistry, podInt(3), podInt(registryID))

	nodes := map[string]uint32{} // node.name -> global id
	defaultSink := ""            // node.name of the default sink
	bound := uint32(0)           // global id of the node we follow, 0: none
	nodeID := uint32(0)          // our proxy id for it

	for c.err == nil {
		id, op, f, err := c.recv()
		if err != nil {
			c.err = err
			break
		}

		switch {
		case id == coreID && op == coreEventPing && len(f) >= 2:
			c.send(coreID, corePong, podInt(f[0].u32()), podInt(f[1].u32()))

		case id == coreID && op == coreEventError && len(f) >= 4:
			fn(Sink{}, fmt.Errorf("pipewire: %s", f[3].str()))

		case id == registryID && op == registryEventGlobal && len(f) >= 5:
			switch global, typ := f[0].u32(), f[2].str(); typ {
			case typeMetadata:
				if f[4].dict()["metadata.name"] == "default" {
					c.bind(global, typ, metadataID)
				}
			case typeNode:
				if name := f[4].dict()["node.name"]; name != "" {
					nodes[name] = global
				}
			}

		case id == registryID && op == registryEventGlobalRemove && len(f) >= 1:
			for name, global := range nodes {
				if global == f[0].u32() {
					delete(nodes, name)
				}
			}
			if bound == f[0].u32() {
				bound = 0 // ids are reused: a new node may come back with this one
			}

		case id == metadataID && op == metadataEventProperty && len(f) >= 4:
			if f[0].u32() != 0 || f[1].str() != "default.audio.sink" {
				continue
			}
			var sink struct{ Name string }
			_ = json.Unmarshal([]byte(f[3].str()), &sink) // None (unset) gives ""
			defaultSink = sink.Name
			if defaultSink == "" {
				fn(Sink{}, errors.New("pipewire: no default sink"))
			}

		case id == nodeID && op == nodeEventParam && len(f) >= 5:
			if s, ok := sinkFromProps(f[4]); ok {
				fn(s, nil)
			}
		}

		// Follow the default sink once both its name and its node are known.
		if global, ok := nodes[defaultSink]; ok && global != bound {
			if nodeID != 0 {
				c.send(coreID, coreDestroy, podInt(nodeID))
			}
			bound, nodeID = global, max(nodeID, metadataID)+1
			c.bind(global, typeNode, nodeID)
			// The server sends the current Props now, then again on every change.
			c.send(nodeID, nodeSubscribeParams, podIDArray(paramProps))
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("pipewire: %w", c.err)
}

func dial() (net.Conn, error) {
	dir := os.Getenv("PIPEWIRE_RUNTIME_DIR")
	if dir == "" {
		dir = os.Getenv("XDG_RUNTIME_DIR")
	}
	name := os.Getenv("PIPEWIRE_REMOTE")
	if name == "" {
		name = "pipewire-0"
	}
	conn, err := net.Dial("unix", filepath.Join(dir, name))
	if err != nil {
		return nil, fmt.Errorf("pipewire connect: %w", err)
	}
	return conn, nil
}

// sinkFromProps reads mute and channelVolumes from a Props object.
// ok is false for a Props object without them: nodes can send more than one.
func sinkFromProps(p pod) (s Sink, ok bool) {
	if p.typ != typeObject || len(p.body) < 8 {
		return Sink{}, false
	}
	var hasMute bool
	var sum float64
	var n int
	for b := p.body[8:]; len(b) >= 16; { // after {type, id}: {key, flags, pod}...
		key := binary.LittleEndian.Uint32(b)
		v, rest, ok := nextPod(b[8:])
		if !ok {
			break
		}
		b = rest
		switch {
		case key == propMute && v.typ == typeBool:
			s.Muted, hasMute = v.u32() != 0, true
		case key == propChannelVolumes && v.typ == typeArray && len(v.body) >= 8 &&
			binary.LittleEndian.Uint32(v.body[4:]) == typeFloat:
			for e := v.body[8:]; len(e) >= 4; e = e[4:] {
				sum += float64(math.Float32frombits(binary.LittleEndian.Uint32(e)))
				n++
			}
		}
	}
	if !hasMute || n == 0 {
		return Sink{}, false
	}
	s.Volume = sum / float64(n)
	return s, true
}
