package osmgeo

// This file is the test side of the extract reader: a minimal .osm.pbf writer so
// the tests carry synthetic extracts instead of a 1.6 GB download. It writes the
// same wire format Geofabrik does — a header block, then one data block — and
// nothing more, so a test extract is a few kilobytes and its content is visible
// in the test that builds it.

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// pbfObject is one node, way or relation of a synthetic extract.
type pbfObject struct {
	Kind string // "node", "way" or "relation"
	ID   int64
	Lat  float64
	Lon  float64
	Tags map[string]string
	// Nodes are the node IDs of a way, in order.
	Nodes []int64
	// Members are the members of a relation, in order.
	Members []pbfMember
}

// pbfMember is one relation member.
type pbfMember struct {
	Type string // "node", "way" or "relation"
	Ref  int64
	Role string
}

// pbfExtract describes one synthetic extract file.
type pbfExtract struct {
	// Replication is the header's replication timestamp in seconds since the
	// epoch; zero leaves it out.
	Replication int64
	// Program is the header's writing program.
	Program string
	Objects []pbfObject
}

// writePBF writes the extract to dir/name and returns its path.
func writePBF(t *testing.T, dir, name string, e pbfExtract) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, e.bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func (e pbfExtract) bytes() []byte {
	var buf bytes.Buffer
	writeBlock(&buf, "OSMHeader", headerBlock(e))
	writeBlock(&buf, "OSMData", dataBlock(e))
	return buf.Bytes()
}

// writeBlock writes one length-prefixed blob holding a zlib-compressed message.
func writeBlock(buf *bytes.Buffer, kind string, payload []byte) {
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(payload); err != nil {
		panic(err)
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	var blob []byte
	blob = appendFieldVarint(blob, 2, uint64(len(payload))) // raw_size
	blob = appendFieldBytes(blob, 3, compressed.Bytes())    // zlib_data
	var header []byte
	header = appendFieldBytes(header, 1, []byte(kind))
	header = appendFieldVarint(header, 3, uint64(len(blob)))
	buf.Write(binary.BigEndian.AppendUint32(nil, uint32(len(header))))
	buf.Write(header)
	buf.Write(blob)
}

func headerBlock(e pbfExtract) []byte {
	var out []byte
	out = appendFieldBytes(out, 4, []byte("OsmSchema-V0.6"))
	out = appendFieldBytes(out, 4, []byte("DenseNodes"))
	if e.Program != "" {
		out = appendFieldBytes(out, 16, []byte(e.Program))
	}
	if e.Replication != 0 {
		out = appendFieldVarint(out, 32, uint64(e.Replication))
	}
	return out
}

// dataBlock writes every object into one PrimitiveBlock. Coordinates use the
// format's default granularity of 100 nanodegrees, as osmium writes them.
func dataBlock(e pbfExtract) []byte {
	// Entry 0 of the string table is the empty string the format reserves; the
	// first real entry is 1.
	strings := []string{""}
	index := map[string]uint64{"": 0}
	sid := func(s string) uint64 {
		if i, ok := index[s]; ok {
			return i
		}
		index[s] = uint64(len(strings))
		strings = append(strings, s)
		return index[s]
	}

	var group []byte
	// Nodes are written in the dense form every real extract uses; the decoder
	// supports no other.
	if dense := denseNodes(e.Objects, sid); len(dense) > 0 {
		group = appendFieldBytes(group, 2, dense)
	}
	for _, o := range e.Objects {
		if o.Kind == "way" {
			group = appendFieldBytes(group, 3, plainWay(o, sid))
		}
	}
	for _, o := range e.Objects {
		if o.Kind == "relation" {
			group = appendFieldBytes(group, 4, plainRelation(o, sid))
		}
	}

	// The string table is written last, once every ID it holds is final.
	var tableBytes []byte
	for _, s := range strings {
		tableBytes = appendFieldBytes(tableBytes, 1, []byte(s))
	}
	var out []byte
	out = appendFieldBytes(out, 1, tableBytes)
	if len(group) > 0 {
		out = appendFieldBytes(out, 2, group)
	}
	return out
}

// denseNodes writes the nodes as one DenseNodes message: parallel delta-coded
// arrays for IDs and coordinates, and a flat keys_vals array with a zero
// separating one node's tags from the next.
func denseNodes(objects []pbfObject, sid func(string) uint64) []byte {
	var nodes []pbfObject
	for _, o := range objects {
		if o.Kind == "node" {
			nodes = append(nodes, o)
		}
	}
	if len(nodes) == 0 {
		return nil
	}
	var ids, lats, lons, keyvals []byte
	var prevID, prevLat, prevLon int64
	for _, n := range nodes {
		ids = appendPackedSint(ids, n.ID-prevID)
		prevID = n.ID
		lat, lon := nanoLat(n.Lat), nanoLon(n.Lon)
		lats = appendPackedSint(lats, lat-prevLat)
		prevLat = lat
		lons = appendPackedSint(lons, lon-prevLon)
		prevLon = lon
		for _, kv := range sortedTags(n.Tags) {
			keyvals = binary.AppendUvarint(keyvals, sid(kv[0]))
			keyvals = binary.AppendUvarint(keyvals, sid(kv[1]))
		}
		keyvals = binary.AppendUvarint(keyvals, 0)
	}
	var out []byte
	out = appendFieldBytes(out, 1, ids)
	out = appendFieldBytes(out, 8, lats)
	out = appendFieldBytes(out, 9, lons)
	out = appendFieldBytes(out, 10, keyvals)
	return out
}

// appendPackedTags appends the packed keys and vals arrays of a way or relation.
func appendPackedTags(buf []byte, tags map[string]string, sid func(string) uint64) []byte {
	sorted := sortedTags(tags)
	if len(sorted) == 0 {
		return buf
	}
	var keys, vals []byte
	for _, kv := range sorted {
		keys = binary.AppendUvarint(keys, sid(kv[0]))
		vals = binary.AppendUvarint(vals, sid(kv[1]))
	}
	buf = appendFieldBytes(buf, 2, keys)
	return appendFieldBytes(buf, 3, vals)
}

// appendPackedSint appends one zigzag varint to a packed repeated field.
func appendPackedSint(buf []byte, value int64) []byte {
	return binary.AppendUvarint(buf, uint64(value<<1)^uint64(value>>63))
}

func plainWay(o pbfObject, sid func(string) uint64) []byte {
	var out []byte
	out = appendFieldVarint(out, 1, uint64(o.ID))
	out = appendPackedTags(out, o.Tags, sid)
	var refs []byte
	var prev int64
	for _, id := range o.Nodes {
		refs = appendPackedSint(refs, id-prev)
		prev = id
	}
	return appendFieldBytes(out, 8, refs)
}

func plainRelation(o pbfObject, sid func(string) uint64) []byte {
	var out []byte
	out = appendFieldVarint(out, 1, uint64(o.ID))
	out = appendPackedTags(out, o.Tags, sid)
	var roles, memids, types []byte
	var prev int64
	for _, m := range o.Members {
		roles = binary.AppendUvarint(roles, sid(m.Role))
		memids = appendPackedSint(memids, m.Ref-prev)
		prev = m.Ref
		var kind uint64
		switch m.Type {
		case "node":
			kind = 0
		case "way":
			kind = 1
		case "relation":
			kind = 2
		}
		types = binary.AppendUvarint(types, kind)
	}
	out = appendFieldBytes(out, 8, roles)
	out = appendFieldBytes(out, 9, memids)
	return appendFieldBytes(out, 10, types)
}

// nanoLat and nanoLon scale degrees to the block's default granularity of 100
// nanodegrees, which is 1e-7 degrees.
func nanoLat(lat float64) int64 { return int64(lat * 1e7) }
func nanoLon(lon float64) int64 { return int64(lon * 1e7) }

// sortedTags returns the tags in key order, so a test extract is byte-stable.
func sortedTags(tags map[string]string) [][2]string {
	out := make([][2]string, 0, len(tags))
	for k, v := range tags {
		out = append(out, [2]string{k, v})
	}
	slices.SortFunc(out, func(a, b [2]string) int { return cmpString(a[0], b[0]) })
	return out
}

// appendFieldVarint appends a wire-type-0 field.
func appendFieldVarint(buf []byte, number int, value uint64) []byte {
	buf = binary.AppendUvarint(buf, uint64(number)<<3)
	return binary.AppendUvarint(buf, value)
}

// appendFieldSint appends a zigzag-encoded varint field, which is how the format
// stores signed deltas.
func appendFieldSint(buf []byte, number int, value int64) []byte {
	return appendFieldVarint(buf, number, uint64(value<<1)^uint64(value>>63))
}

// appendFieldBytes appends a wire-type-2 field.
func appendFieldBytes(buf []byte, number int, value []byte) []byte {
	buf = binary.AppendUvarint(buf, uint64(number)<<3|2)
	buf = binary.AppendUvarint(buf, uint64(len(value)))
	return append(buf, value...)
}
