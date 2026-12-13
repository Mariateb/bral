// mkicon écrit rsrc_windows_amd64.syso : l'icône de bral sous forme de ressource Windows,
// que « go build » intègre automatiquement à bral.exe.
//
//	cd src && go run ./outils/mkicon
package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"os"

	"bral/icone"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	lang        = 0x040C // français (France)
)

func main() {
	n := len(icone.Sizes)
	var pngs [][]byte
	for _, s := range icone.Sizes {
		pngs = append(pngs, icone.PNG(s))
	}
	// Données du groupe d'icônes (GRPICONDIR).
	var grp bytes.Buffer
	binary.Write(&grp, binary.LittleEndian, [3]uint16{0, 1, uint16(n)})
	for i, s := range icone.Sizes {
		binary.Write(&grp, binary.LittleEndian, struct {
			W, H, Colors, Reserved uint8
			Planes, Bits           uint16
			Size                   uint32
			ID                     uint16
		}{uint8(s % 256), uint8(s % 256), 0, 0, 1, 32, uint32(len(pngs[i])), uint16(i + 1)})
	}
	blobs := append(pngs, grp.Bytes())

	// Arbre de ressources : type → nom → langue → données.
	dirSize := func(entries int) int { return 16 + 8*entries }
	rootOff := 0
	iconDirOff := rootOff + dirSize(2)
	grpDirOff := iconDirOff + dirSize(n)
	langOff := grpDirOff + dirSize(1) // n+1 répertoires de langue
	dataEntryOff := langOff + (n+1)*dirSize(1)
	blobOff := dataEntryOff + (n+1)*16

	var sec bytes.Buffer
	w := func(v any) { binary.Write(&sec, binary.LittleEndian, v) }
	dir := func(ids []uint32, offs []uint32, sub bool) {
		w([2]uint32{0, 0})                           // caractéristiques, date
		w([4]uint16{0, 0, 0, uint16(len(ids))})       // version, entrées nommées, entrées par ID
		for i := range ids {
			o := offs[i]
			if sub {
				o |= 0x80000000
			}
			w([2]uint32{ids[i], o})
		}
	}
	// racine
	dir([]uint32{rtIcon, rtGroupIcon}, []uint32{uint32(iconDirOff), uint32(grpDirOff)}, true)
	// RT_ICON : ID 1..n
	var ids, offs []uint32
	for i := 0; i < n; i++ {
		ids = append(ids, uint32(i+1))
		offs = append(offs, uint32(langOff+i*dirSize(1)))
	}
	dir(ids, offs, true)
	// RT_GROUP_ICON : ID 1
	dir([]uint32{1}, []uint32{uint32(langOff + n*dirSize(1))}, true)
	// langues → entrées de données
	for i := 0; i <= n; i++ {
		dir([]uint32{lang}, []uint32{uint32(dataEntryOff + i*16)}, false)
	}
	// entrées de données (OffsetToData = RVA : à reloger)
	var relocs []uint32
	off := blobOff
	var blobOffs []int
	for _, b := range blobs {
		off = (off + 7) &^ 7
		blobOffs = append(blobOffs, off)
		off += len(b)
	}
	for i, b := range blobs {
		relocs = append(relocs, uint32(sec.Len()))
		w([4]uint32{uint32(blobOffs[i]), uint32(len(b)), 0, 0})
	}
	for i, b := range blobs {
		for sec.Len() < blobOffs[i] {
			sec.WriteByte(0)
		}
		sec.Write(b)
	}
	for sec.Len()%8 != 0 {
		sec.WriteByte(0)
	}

	// Fichier objet COFF : en-tête, section .rsrc, données, relocations, table des symboles.
	var out bytes.Buffer
	o := func(v any) { binary.Write(&out, binary.LittleEndian, v) }
	const hdr, shdr = 20, 40
	dataPtr := hdr + shdr
	relocPtr := dataPtr + sec.Len()
	symPtr := relocPtr + 10*len(relocs)
	o(struct {
		Machine                      uint16
		Sections                     uint16
		Time, SymPtr, Syms           uint32
		OptSize, Characteristics uint16
	}{0x8664, 1, 0, uint32(symPtr), 1, 0, 0})
	o(struct {
		Name                                   [8]byte
		VSize, VAddr, RawSize, RawPtr, RelPtr  uint32
		LinePtr                                uint32
		NRel, NLine                            uint16
		Characteristics                        uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(sec.Len()), uint32(dataPtr), uint32(relocPtr), 0, uint16(len(relocs)), 0, 0x40000040})
	out.Write(sec.Bytes())
	for _, r := range relocs {
		o(struct {
			Addr, Sym uint32
			Type      uint16
		}{r, 0, 3}) // IMAGE_REL_AMD64_ADDR32NB
	}
	o(struct {
		Name    [8]byte
		Value   uint32
		Section int16
		Type    uint16
		Class   uint8
		Aux     uint8
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 1, 0, 3, 0})
	o(uint32(4)) // table des chaînes vide
	if err := os.WriteFile("rsrc_windows_amd64.syso", out.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("rsrc_windows_amd64.syso écrit (%d octets, %d tailles)", out.Len(), n)
}
