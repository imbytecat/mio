// Package stencil keeps long texts that are the same for everyone but for a
// few places. Filling these in takes neither the time to compress the text
// again nor the memory to hold it.
package stencil

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/binary"
	"hash/crc32"
	"io"
)

// Text is a compressed text with gaps.
type Text struct {
	// parts are what is before, between and behind the gaps.
	parts []part
}

// part is a piece of text in whole blocks of a gzip file, which refer to
// nothing outside of the piece. So other blocks can go between two of them.
type part struct {
	blocks []byte
	sum    uint32
	size   int
}

// New compresses a text. Its gaps are wherever it has a word.
func New(text []byte, gap string) *Text {
	var t Text
	var buf bytes.Buffer
	zw, _ := flate.NewWriter(&buf, flate.DefaultCompression)
	for piece := range bytes.SplitSeq(text, []byte(gap)) {
		buf.Reset()
		zw.Reset(&buf)
		zw.Write(piece)
		// The next block starts at a whole byte.
		zw.Flush()
		t.parts = append(t.parts, part{bytes.Clone(buf.Bytes()), crc32.ChecksumIEEE(piece), len(piece)})
	}
	return &t
}

// Size is how many bytes it takes.
func (t *Text) Size() int {
	size := 0
	for _, p := range t.parts {
		size += len(p.blocks)
	}
	return size
}

// Filled is a text with something in its gaps.
type Filled struct {
	// pieces are those of a gzip file.
	pieces [][]byte
	// Length is that of the text, and Compressed that of the gzip file.
	Length, Compressed int
}

const (
	gzipHeader = "\x1f\x8b\x08\x00\x00\x00\x00\x00\x00\xff" // no name, time or system
	lastBlock  = "\x01\x00\x00\xff\xff"                     // an empty one
	// plainBlock is how much goes into a block that is not compressed.
	plainBlock = 1<<16 - 1
)

// Fill puts the same into every gap.
func (t *Text) Fill(with string) *Filled {
	var f Filled
	add := func(b []byte) {
		f.pieces = append(f.pieces, b)
		f.Compressed += len(b)
	}
	var fill []byte
	for rest := []byte(with); len(rest) > 0; {
		n := min(len(rest), plainBlock)
		fill = append(fill, 0)
		fill = binary.LittleEndian.AppendUint16(fill, uint16(n))
		fill = binary.LittleEndian.AppendUint16(fill, ^uint16(n))
		fill, rest = append(fill, rest[:n]...), rest[n:]
	}
	sum, own := uint32(0), crc32.ChecksumIEEE([]byte(with))
	add([]byte(gzipHeader))
	for i, p := range t.parts {
		if i > 0 {
			add(fill)
			sum = joined(sum, own, len(with))
			f.Length += len(with)
		}
		add(p.blocks)
		sum = joined(sum, p.sum, p.size)
		f.Length += p.size
	}
	end := binary.LittleEndian.AppendUint32([]byte(lastBlock), sum)
	add(binary.LittleEndian.AppendUint32(end, uint32(f.Length)))
	return &f
}

// Gzip writes the text as a gzip file.
func (f *Filled) Gzip(w io.Writer) error {
	for _, piece := range f.pieces {
		if _, err := w.Write(piece); err != nil {
			return err
		}
	}
	return nil
}

// Plain reads the text.
func (f *Filled) Plain() io.Reader {
	readers := make([]io.Reader, len(f.pieces))
	for i, piece := range f.pieces {
		readers[i] = bytes.NewReader(piece)
	}
	zr, err := gzip.NewReader(io.MultiReader(readers...))
	if err != nil {
		panic(err) // the header is ours
	}
	return zr
}

// joined is the checksum of two texts one behind the other, by those of the
// two and the length of the second. A checksum is the rest of a division of
// polynomials, with the highest term in the lowest bit: a text of n bytes
// behind another multiplies that by x to the power of 8n.
func joined(first, second uint32, n int) uint32 {
	power, square := uint32(1)<<31, uint32(1)<<23
	for ; n > 0; n >>= 1 {
		if n&1 == 1 {
			power = times(power, square)
		}
		square = times(square, square)
	}
	return times(power, first) ^ second
}

// times multiplies two rests.
func times(a, b uint32) uint32 {
	product := uint32(0)
	for ; a != 0; a <<= 1 {
		if a>>31 == 1 {
			product ^= b
		}
		b = b>>1 ^ crc32.IEEE&-(b&1)
	}
	return product
}
