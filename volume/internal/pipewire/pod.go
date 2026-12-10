package pipewire

import "encoding/binary"

// SPA POD types, from spa/utils/type.h.
const (
	typeBool   = 2
	typeID     = 3
	typeInt    = 4
	typeFloat  = 6
	typeString = 8
	typeArray  = 13
	typeStruct = 14
	typeObject = 15
)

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
	if uint64(len(b)) < 8+uint64(size) {
		return pod{}, nil, false
	}
	p = pod{typ: binary.LittleEndian.Uint32(b[4:]), body: b[8 : 8+size]}
	end := 8 + (uint64(size)+7)&^7
	return p, b[min(end, uint64(len(b))):], true
}

// fields returns a Struct's fields, or nil for any other POD.
func (p pod) fields() []pod {
	if p.typ != typeStruct {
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
	if p.typ != typeString || len(p.body) == 0 {
		return ""
	}
	return string(p.body[:len(p.body)-1]) // drop the NUL
}

// dict reads a dict: a Struct {Int n, String key, String value, ...}.
func (p pod) dict() map[string]string {
	f := p.fields()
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
	return podRaw(typeInt, binary.LittleEndian.AppendUint32(nil, v))
}

func podString(s string) []byte {
	return podRaw(typeString, append([]byte(s), 0))
}

func podStruct(fields ...[]byte) []byte {
	var body []byte
	for _, f := range fields {
		body = append(body, f...)
	}
	return podRaw(typeStruct, body)
}

func podDict(kv ...string) []byte {
	fields := [][]byte{podInt(uint32(len(kv) / 2))}
	for _, s := range kv {
		fields = append(fields, podString(s))
	}
	return podStruct(fields...)
}

// podIDArray is an Array of one Id.
func podIDArray(id uint32) []byte {
	body := binary.LittleEndian.AppendUint32(nil, 4) // child size
	body = binary.LittleEndian.AppendUint32(body, typeID)
	body = binary.LittleEndian.AppendUint32(body, id)
	return podRaw(typeArray, body)
}
