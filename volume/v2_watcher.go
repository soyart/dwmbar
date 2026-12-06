package volume

// Event-driven volume: sessions for [v2.Watch], one per backend.
// Each keeps one connection open and re-reads the default sink's volume
// only when the server says something changed.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	v2 "dwmbar/v2"

	"github.com/godbus/dbus/v5"
	"github.com/jfreymuth/pulse/proto"
)

const (
	// PulseAudio's own D-Bus API (module-dbus-protocol). PulseAudio only:
	// pipewire-pulse has no D-Bus API.
	BackendPulseAudioDBus = "pulseaudio-dbus"
	// PulseAudio native protocol over its UNIX socket. Works with PulseAudio
	// and with PipeWire's pulse server (pipewire-pulse).
	BackendPulseAudioSocket = "pulseaudio-socket"
	// PipeWire native protocol over its UNIX socket.
	BackendPipewireSocket = "pipewire-socket"
)

// refreshDefault is the heartbeat when the configured interval is not set:
// sessions re-read the volume after this long without any event.
const refreshDefault = 30 * time.Second

type session = func(ctx context.Context, emit v2.Emit) error

// pulseVolumeNorm is PA_VOLUME_NORM, the raw PulseAudio volume for 100%.
const pulseVolumeNorm = 0x10000

func volumeFromPulse[V ~uint32](channels []V, muted bool) (volume, error) {
	if len(channels) == 0 {
		return volume{}, errors.New("sink has no channels")
	}
	var sum uint64
	for _, c := range channels {
		sum += uint64(c)
	}
	avg := float64(sum) / float64(len(channels))
	return volume{percent: avg / pulseVolumeNorm * 100, muted: muted}, nil
}

// PulseAudio D-Bus

const (
	pulseCorePath         = "/org/pulseaudio/core1"
	pulseCore             = "org.PulseAudio.Core1"
	pulseDevice           = "org.PulseAudio.Core1.Device"
	pulseFallbackUpdated  = pulseCore + ".FallbackSinkUpdated"
	pulseFallbackUnset    = pulseCore + ".FallbackSinkUnset"
	pulseVolumeUpdated    = pulseDevice + ".VolumeUpdated"
	pulseMuteUpdated      = pulseDevice + ".MuteUpdated"
	pulseServerLookupPath = "/org/pulseaudio/server_lookup1"
	// pulseDest is PulseAudio's name on the session bus. A peer connection ignores it,
	// but godbus always sends a destination, and libdbus drops the connection on an empty one.
	pulseDest = "org.PulseAudio1"
)

func sessionPulseDBus(refresh time.Duration) session {
	return func(ctx context.Context, emit v2.Emit) error {
		conn, err := dialPulseDBus()
		if err != nil {
			return fmt.Errorf("pulseaudio dbus: %w", err)
		}
		defer conn.Close()

		// A peer connection has no bus daemon, so no match rules:
		// the server sends only the signals we ask for. Empty objects: all objects.
		core := conn.Object(pulseDest, pulseCorePath)
		for _, s := range []string{pulseFallbackUpdated, pulseFallbackUnset, pulseVolumeUpdated, pulseMuteUpdated} {
			err := core.Call(pulseCore+".ListenForSignal", 0, s, []dbus.ObjectPath{}).Err
			if err != nil {
				return fmt.Errorf("pulseaudio dbus listen %s: %w", s, err)
			}
		}
		signals := make(chan *dbus.Signal, 10)
		conn.Signal(signals)

		v, sink, err := getVolumePulseDBus(conn)
		emit(v, err)
		for {
			select {
			case <-ctx.Done():
				return nil

			case <-time.After(refresh):
				v, sink, err = getVolumePulseDBus(conn)
				emit(v, err)

			case sig, ok := <-signals:
				if !ok {
					return errors.New("pulseaudio dbus: connection closed")
				}
				switch sig.Name {
				case pulseVolumeUpdated, pulseMuteUpdated:
					if sig.Path != sink { // another sink, or a source
						continue
					}
				case pulseFallbackUpdated, pulseFallbackUnset:
				default:
					continue
				}
				v, sink, err = getVolumePulseDBus(conn)
				emit(v, err)
			}
		}
	}
}

// dialPulseDBus asks the session bus where PulseAudio's D-Bus server is,
// then opens a peer connection to it.
func dialPulseDBus() (*dbus.Conn, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	var addr string
	err = bus.Object(pulseDest, pulseServerLookupPath).
		StoreProperty("org.PulseAudio.ServerLookup1.Address", &addr)
	bus.Close()
	if err != nil {
		return nil, fmt.Errorf("server address (is module-dbus-protocol loaded?): %w", err)
	}

	conn, err := dbus.Dial(addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	if err := conn.Auth(nil); err != nil {
		conn.Close()
		return nil, fmt.Errorf("auth %s: %w", addr, err)
	}
	return conn, nil
}

// getVolumePulseDBus reads the fallback (default) sink's volume, and returns
// the sink's path so signals from other devices can be skipped.
func getVolumePulseDBus(conn *dbus.Conn) (volume, dbus.ObjectPath, error) {
	var sink dbus.ObjectPath
	err := conn.Object(pulseDest, pulseCorePath).StoreProperty(pulseCore+".FallbackSink", &sink)
	if err != nil {
		return volume{}, "", fmt.Errorf("pulseaudio dbus fallback sink: %w", err)
	}
	obj := conn.Object(pulseDest, sink)
	var channels []uint32
	if err := obj.StoreProperty(pulseDevice+".Volume", &channels); err != nil {
		return volume{}, sink, fmt.Errorf("pulseaudio dbus volume: %w", err)
	}
	var muted bool
	if err := obj.StoreProperty(pulseDevice+".Mute", &muted); err != nil {
		return volume{}, sink, fmt.Errorf("pulseaudio dbus mute: %w", err)
	}
	v, err := volumeFromPulse(channels, muted)
	return v, sink, err
}

// PulseAudio native socket

func sessionPulseSocket(refresh time.Duration) session {
	return func(ctx context.Context, emit v2.Emit) error {
		c, conn, err := connectPulse()
		if err != nil {
			return err
		}
		defer conn.Close()

		// Callback runs on the library's read loop. It must not call c.Request
		// (the reply would never be read), so it only signals.
		changed := make(chan struct{}, 1)
		closed := make(chan struct{})
		c.Callback = func(msg any) {
			switch msg := msg.(type) {
			case *proto.SubscribeEvent:
				// Any sink event (volume, mute, added, removed),
				// or a server event (default sink switched).
				switch msg.Event.GetFacility() {
				case proto.EventSink, proto.EventServer:
					select {
					case changed <- struct{}{}:
					default: // a re-read is already pending
					}
				}
			case *proto.ConnectionClosed: // sent once, on EOF
				close(closed)
			}
		}
		err = c.Request(&proto.Subscribe{
			Mask: proto.SubscriptionMaskSink | proto.SubscriptionMaskServer,
		}, nil)
		if err != nil {
			return fmt.Errorf("pulse subscribe: %w", err)
		}

		for {
			v, err := getVolumePulseSocket(c)
			var serverErr proto.Error
			if err != nil && !errors.As(err, &serverErr) {
				return err // broken connection or timeout, not an error reply
			}
			emit(v, err)

			select {
			case <-ctx.Done():
				return nil
			case <-changed:
			case <-time.After(refresh): // a request on a dead connection fails: reconnect
			case <-closed:
				return errors.New("pulse: connection closed")
			}
		}
	}
}

func connectPulse() (*proto.Client, net.Conn, error) {
	c, conn, err := proto.Connect("") // "": $PULSE_SERVER, or the default socket
	if err != nil {
		return nil, nil, fmt.Errorf("pulse connect: %w", err)
	}
	err = c.Request(&proto.SetClientName{
		Props: proto.PropList{
			"application.name":           proto.PropListString("dwmbar"),
			"application.process.id":     proto.PropListString(strconv.Itoa(os.Getpid())),
			"application.process.binary": proto.PropListString("dwmbar"),
		},
	}, &proto.SetClientNameReply{})
	if err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("pulse set client name: %w", err)
	}
	return c, conn, nil
}

func getVolumePulseSocket(c *proto.Client) (volume, error) {
	var server proto.GetServerInfoReply
	if err := c.Request(&proto.GetServerInfo{}, &server); err != nil {
		return volume{}, fmt.Errorf("pulse server info: %w", err)
	}
	var sink proto.GetSinkInfoReply
	err := c.Request(&proto.GetSinkInfo{
		SinkIndex: proto.Undefined,
		SinkName:  server.DefaultSinkName,
	}, &sink)
	if err != nil {
		return volume{}, fmt.Errorf("pulse sink info '%s': %w", server.DefaultSinkName, err)
	}
	return volumeFromPulse(sink.ChannelVolumes, sink.Mute)
}

// PipeWire native socket
//
// Only the few messages needed to follow the default sink: no libpipewire.
// The server pushes every change, and a dead server closes the socket,
// so this session has no heartbeat.
// See src/modules/module-protocol-native/protocol-native.c in PipeWire's source.

const (
	pwCoreID     = 0 // fixed proxy ids
	pwClientID   = 1
	pwRegistryID = 2
	pwMetadataID = 3 // first id we pick ourselves

	pwCoreHello, pwCorePong, pwCoreGetRegistry, pwCoreDestroy = 1, 3, 5, 7 // methods
	pwCoreEventPing, pwCoreEventError                         = 2, 3       // events
	pwClientUpdateProperties                                  = 2
	pwRegistryBind                                            = 1
	pwRegistryEventGlobal, pwRegistryEventGlobalRemove        = 0, 1
	pwNodeSubscribeParams                                     = 1
	pwNodeEventParam                                          = 1
	pwMetadataEventProperty                                   = 0

	pwTypeNode     = "PipeWire:Interface:Node"
	pwTypeMetadata = "PipeWire:Interface:Metadata"

	spaParamProps                             = 2       // SPA_PARAM_Props
	spaPropMute                               = 0x10004 // SPA_PROP_mute: Bool
	spaPropChannelVolumes                     = 0x10008 // SPA_PROP_channelVolumes: Array of Float, linear
	spaTypeBool, spaTypeID, spaTypeInt        = 2, 3, 4
	spaTypeFloat, spaTypeString, spaTypeArray = 6, 8, 13
	spaTypeStruct, spaTypeObject              = 14, 15
)

func sessionPipewireSocket(ctx context.Context, emit v2.Emit) error {
	conn, err := dialPipewire()
	if err != nil {
		return err
	}
	defer conn.Close()
	// Reads block, so closing the connection is how ctx stops them.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	pw := &pwConn{rw: conn}
	err = errors.Join(
		pw.send(pwCoreID, pwCoreHello, podStruct(podInt(4))), // PW_VERSION_CORE
		pw.send(pwClientID, pwClientUpdateProperties, podStruct(podDict(
			"application.name", "dwmbar",
			"application.process.id", strconv.Itoa(os.Getpid()),
		))),
		pw.send(pwCoreID, pwCoreGetRegistry, podStruct(podInt(3), podInt(pwRegistryID))),
	)
	if err != nil {
		return fmt.Errorf("pipewire hello: %w", err)
	}

	nodes := map[string]uint32{} // node.name -> global id
	defaultSink := ""            // node.name of the default sink
	bound := uint32(0)           // global id of the node we follow, 0: none
	nodeID := uint32(0)          // our proxy id for it
	nextID := uint32(pwMetadataID + 1)

	for {
		id, op, msg, err := pw.recv()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("pipewire: %w", err)
		}
		f := podFields(msg)

		switch {
		case id == pwCoreID && op == pwCoreEventPing && len(f) >= 2:
			err = pw.send(pwCoreID, pwCorePong, podStruct(podInt(f[0].u32()), podInt(f[1].u32())))

		case id == pwCoreID && op == pwCoreEventError && len(f) >= 4:
			emit(nil, fmt.Errorf("pipewire: %s", f[3].str()))

		case id == pwRegistryID && op == pwRegistryEventGlobal && len(f) >= 5:
			global, typ, props := f[0].u32(), f[2].str(), podDictValues(f[4])
			switch {
			case typ == pwTypeMetadata && props["metadata.name"] == "default":
				err = pw.send(pwRegistryID, pwRegistryBind,
					podStruct(podInt(global), podString(typ), podInt(3), podInt(pwMetadataID)))
			case typ == pwTypeNode && props["node.name"] != "":
				nodes[props["node.name"]] = global
			}

		case id == pwRegistryID && op == pwRegistryEventGlobalRemove && len(f) >= 1:
			for name, global := range nodes {
				if global == f[0].u32() {
					delete(nodes, name)
				}
			}
			if bound == f[0].u32() {
				bound = 0 // ids are reused: a new node may come back with this one
			}

		case id == pwMetadataID && op == pwMetadataEventProperty && len(f) >= 4:
			if f[0].u32() != 0 || f[1].str() != "default.audio.sink" {
				continue
			}
			var sink struct{ Name string }
			_ = json.Unmarshal([]byte(f[3].str()), &sink) // None (unset) gives ""
			defaultSink = sink.Name
			if defaultSink == "" {
				emit(nil, errors.New("pipewire: no default sink"))
			}

		case id == nodeID && op == pwNodeEventParam && len(f) >= 5:
			if v, ok := volumeFromProps(f[4]); ok {
				emit(v, nil)
			}
		}
		if err != nil {
			return fmt.Errorf("pipewire: %w", err)
		}

		// Follow the default sink once both its name and its node are known.
		if global, ok := nodes[defaultSink]; ok && global != bound {
			if nodeID != 0 {
				err = pw.send(pwCoreID, pwCoreDestroy, podStruct(podInt(nodeID)))
			}
			bound, nodeID = global, nextID
			nextID++
			err = errors.Join(err,
				pw.send(pwRegistryID, pwRegistryBind,
					podStruct(podInt(global), podString(pwTypeNode), podInt(3), podInt(nodeID))),
				// The server sends the current Props now, then again on every change.
				pw.send(nodeID, pwNodeSubscribeParams, podStruct(podIDArray(spaParamProps))),
			)
			if err != nil {
				return fmt.Errorf("pipewire: %w", err)
			}
		}
	}
}

func dialPipewire() (net.Conn, error) {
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

// volumeFromProps reads mute and channelVolumes from a Props object.
// ok is false for a Props object without them: nodes can send more than one.
func volumeFromProps(p pod) (volume, bool) {
	if p.typ != spaTypeObject || len(p.body) < 8 {
		return volume{}, false
	}
	var muted, hasMute bool
	var volumes []float32
	for b := p.body[8:]; len(b) >= 16; { // {key, flags, pod}...
		key := binary.LittleEndian.Uint32(b)
		v, rest, ok := nextPod(b[8:])
		if !ok {
			break
		}
		b = rest
		switch {
		case key == spaPropMute && v.typ == spaTypeBool:
			muted, hasMute = v.u32() != 0, true
		case key == spaPropChannelVolumes && v.typ == spaTypeArray && len(v.body) >= 8 &&
			binary.LittleEndian.Uint32(v.body[4:]) == spaTypeFloat:
			for e := v.body[8:]; len(e) >= 4; e = e[4:] {
				volumes = append(volumes, math.Float32frombits(binary.LittleEndian.Uint32(e)))
			}
		}
	}
	if !hasMute || len(volumes) == 0 {
		return volume{}, false
	}
	var sum float64
	for _, v := range volumes {
		sum += float64(v)
	}
	// Volumes are linear; wpctl and pavucontrol show them cubic.
	return volume{percent: math.Cbrt(sum/float64(len(volumes))) * 100, muted: muted}, true
}

// pwConn reads and writes PipeWire native protocol messages:
// a 16-byte header {id, opcode<<24 | size, seq, n_fds}, then a POD struct.
type pwConn struct {
	rw  io.ReadWriter
	seq uint32
}

func (c *pwConn) send(id, opcode uint32, body []byte) error {
	hdr := make([]byte, 16, 16+len(body))
	binary.LittleEndian.PutUint32(hdr[0:], id)
	binary.LittleEndian.PutUint32(hdr[4:], opcode<<24|uint32(len(body)))
	binary.LittleEndian.PutUint32(hdr[8:], c.seq)
	c.seq++
	_, err := c.rw.Write(append(hdr, body...))
	return err
}

// recv returns the next message's first POD (a struct): anything after it,
// like the footer newer servers append, is dropped.
func (c *pwConn) recv() (id, opcode uint32, msg pod, err error) {
	var hdr [16]byte
	if _, err := io.ReadFull(c.rw, hdr[:]); err != nil {
		return 0, 0, pod{}, err
	}
	id = binary.LittleEndian.Uint32(hdr[0:])
	size := binary.LittleEndian.Uint32(hdr[4:])
	body := make([]byte, size&0xffffff)
	if _, err := io.ReadFull(c.rw, body); err != nil {
		return 0, 0, pod{}, err
	}
	msg, _, _ = nextPod(body)
	return id, size >> 24, msg, nil
}

// pod is one SPA POD: {size, type} then a body, padded to 8 bytes.
type pod struct {
	typ  uint32
	body []byte
}

func nextPod(b []byte) (p pod, rest []byte, ok bool) {
	if len(b) < 8 {
		return pod{}, nil, false
	}
	size := binary.LittleEndian.Uint32(b)
	end := 8 + (uint64(size)+7)&^7
	if uint64(len(b)) < 8+uint64(size) {
		return pod{}, nil, false
	}
	p = pod{typ: binary.LittleEndian.Uint32(b[4:]), body: b[8 : 8+size]}
	return p, b[min(end, uint64(len(b))):], true
}

// podFields returns a struct's fields, or nil for any other POD.
func podFields(p pod) []pod {
	if p.typ != spaTypeStruct {
		return nil
	}
	var fields []pod
	for b := p.body; ; {
		f, rest, ok := nextPod(b)
		if !ok {
			return fields
		}
		fields, b = append(fields, f), rest
	}
}

// u32 returns an Int, Id or Bool POD's value.
func (p pod) u32() uint32 {
	if len(p.body) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(p.body)
}

// str returns a String POD's value: "" for None and other types.
func (p pod) str() string {
	if p.typ != spaTypeString || len(p.body) == 0 {
		return ""
	}
	return string(p.body[:len(p.body)-1]) // drop the NUL
}

// podDictValues reads a dict: a struct {Int n, String key, String value, ...}.
func podDictValues(p pod) map[string]string {
	f := podFields(p)
	dict := make(map[string]string, len(f)/2)
	for i := 1; i+1 < len(f); i += 2 {
		dict[f[i].str()] = f[i+1].str()
	}
	return dict
}

func podRaw(typ uint32, body []byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(body)))
	b = binary.LittleEndian.AppendUint32(b, typ)
	b = append(b, body...)
	return append(b, make([]byte, (8-len(body)%8)%8)...)
}

func podInt(v uint32) []byte {
	return podRaw(spaTypeInt, binary.LittleEndian.AppendUint32(nil, v))
}

func podString(s string) []byte {
	return podRaw(spaTypeString, append([]byte(s), 0))
}

func podStruct(fields ...[]byte) []byte {
	var body []byte
	for _, f := range fields {
		body = append(body, f...)
	}
	return podRaw(spaTypeStruct, body)
}

func podDict(kv ...string) []byte {
	fields := [][]byte{podInt(uint32(len(kv) / 2))}
	for _, s := range kv {
		fields = append(fields, podString(s))
	}
	return podStruct(fields...)
}

func podIDArray(ids ...uint32) []byte {
	body := binary.LittleEndian.AppendUint32(nil, 4) // child size
	body = binary.LittleEndian.AppendUint32(body, spaTypeID)
	for _, id := range ids {
		body = binary.LittleEndian.AppendUint32(body, id)
	}
	return podRaw(spaTypeArray, body)
}
