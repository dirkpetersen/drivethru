package drive

import (
	"bytes"
	"math"
	"path"
	"strings"
)

// headSize is how much of the start of a file is looked at.
const headSize = 64 << 10

// typedExts are file types that are either text or start with one of the
// magics: random data in them means that something encrypted the file.
var typedExts = func() map[string]bool {
	m := map[string]bool{}
	for _, e := range strings.Fields(`doc docx docm dot dotx xls xlsx xlsm xlsb ppt pptx pptm odt ods odp vsd vsdx rtf pdf ps eps
		txt md csv tsv json xml yaml yml html htm css log ini cfg conf toml tex bib sql svg
		c h cc cpp hpp py ipynb r rmd m jl js ts go java pl sh bat ps1 f f90 fa fasta fastq fq sam vcf bed gff gtf
		png jpg jpeg gif bmp tif tiff webp heic psd wav flac ogg mp3 mp4 m4a mov avi mkv
		zip gz tgz bz2 xz zst 7z rar bam h5 hdf5 nc parquet npy npz rds rda sqlite db`) {
		m["."+e] = true
	}
	return m
}()

// magics are the starts of file types whose content can look random because
// it is compressed. Password-protected Office files are OLE files.
var magics = func() [][]byte {
	var m [][]byte
	for _, s := range []string{"PK\x03\x04", "PK\x05\x06", "\xd0\xcf\x11\xe0", "%PDF", "%!PS", "{\\rtf",
		"\x1f\x8b", "BZh", "\xfd7zXZ", "\x28\xb5\x2f\xfd", "\x04\x22\x4d\x18", "7z\xbc\xaf", "Rar!", "\x5d\x00\x00",
		"\x89PNG", "\xff\xd8\xff", "GIF8", "BM", "II*\x00", "MM\x00*", "II+\x00", "MM\x00+", "RIFF", "8BPS", "fLaC", "OggS", "ID3", "\xff\xfb", "\xff\xf3", "\xff\xf2", "\x1aE\xdf\xa3",
		"\x89HDF", "CDF", "PAR1", "\x93NUMPY", "SQLite format 3", "MZ", "\x7fELF", "wOFF", "wOF2", "CRAM", "MSCF"} {
		m = append(m, []byte(s))
	}
	return m
}()

// looksEncrypted reports whether head, the start of a file, is random data
// without the mark of a known compressed file type.
func looksEncrypted(head []byte) bool {
	if len(head) < 256 {
		return false // too short to tell
	}
	for _, m := range magics {
		if bytes.HasPrefix(head, m) {
			return false
		}
	}
	if string(head[4:8]) == "ftyp" || string(head[128:132]) == "DICM" { // mp4, heic; DICOM
		return false
	}
	var count [256]int
	for _, b := range head {
		count[b]++
	}
	n, bits := float64(len(head)), 0.0
	for _, c := range count {
		if c > 0 {
			p := float64(c) / n
			bits -= p * math.Log2(p)
		}
	}
	// Random data has just under 8 bits per byte, less in a short sample.
	// Text has under 6, most uncompressed data under 7.
	return bits > 8-0.04-260/n
}

// wasTyped reports whether name says that the file is, or was before
// something was added to its name (report.docx.locked), of a type in typedExts.
func wasTyped(name string) bool {
	ext := path.Ext(name)
	return typedExts[strings.ToLower(ext)] || typedExts[strings.ToLower(path.Ext(strings.TrimSuffix(name, ext)))]
}
