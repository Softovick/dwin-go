package adv

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FAT32 geometry used for the SD-card update image. The panel's bootloader reads a
// plain FAT32 card: one 8.3 name level inside DWIN_SET, no journal and no fragmentation.
const (
	DiskSector    = 512
	DiskSPC       = 8 // 4 KiB clusters
	DiskReserved  = 32
	DiskFATs      = 2
	DiskPartStart = 2048 // 1 MiB alignment
	diskAttrDir   = 0x10
	diskAttrFile  = 0x20
)

// MakeImage writes a FAT32 image containing DWIN_SET/<files>. Keys may be plain names
// or paths beginning with DWIN_SET/.
func MakeImage(path string, files map[string][]byte, sizeMB int, label string) error {
	if sizeMB <= 0 {
		sizeMB = 64
	}
	totalBytes := sizeMB * 1024 * 1024
	partSectors := totalBytes/DiskSector - DiskPartStart
	fatSectors, dataSectors := fat32Geometry(partSectors)
	firstData := DiskReserved + DiskFATs*fatSectors
	clusters := dataSectors / DiskSPC
	if clusters < 32 {
		return fmt.Errorf("image is too small for FAT32")
	}
	image := make([]byte, totalBytes)

	// --- MBR ---------------------------------------------------------
	image[510], image[511] = 0x55, 0xAA
	const pe = 446
	image[pe+4] = 0x0C // FAT32 LBA
	binary.LittleEndian.PutUint32(image[pe+8:], DiskPartStart)
	binary.LittleEndian.PutUint32(image[pe+12:], uint32(partSectors))

	base := DiskPartStart * DiskSector
	part := image[base : base+partSectors*DiskSector]
	// --- boot sector -------------------------------------------------
	boot := make([]byte, DiskSector)
	boot[0], boot[1], boot[2] = 0xEB, 0x58, 0x90
	copy(boot[3:], "MSWIN4.1")
	binary.LittleEndian.PutUint16(boot[11:], DiskSector)
	boot[13] = DiskSPC
	binary.LittleEndian.PutUint16(boot[14:], DiskReserved)
	boot[16] = DiskFATs
	boot[21] = 0xF8
	binary.LittleEndian.PutUint16(boot[24:], 63)
	binary.LittleEndian.PutUint16(boot[26:], 255)
	binary.LittleEndian.PutUint32(boot[28:], DiskPartStart)
	binary.LittleEndian.PutUint32(boot[32:], uint32(partSectors))
	binary.LittleEndian.PutUint32(boot[36:], uint32(fatSectors))
	binary.LittleEndian.PutUint32(boot[44:], 2) // root cluster
	binary.LittleEndian.PutUint16(boot[48:], 1) // FSInfo
	binary.LittleEndian.PutUint16(boot[50:], 6) // backup boot
	boot[64] = 0x80
	boot[66] = 0x29
	binary.LittleEndian.PutUint32(boot[67:], 0x20261213)
	copy(boot[71:82], diskLabel(label))
	copy(boot[82:90], "FAT32   ")
	boot[510], boot[511] = 0x55, 0xAA
	copy(part[0:DiskSector], boot)
	copy(part[6*DiskSector:7*DiskSector], boot)

	// --- FSInfo ------------------------------------------------------
	fsinfo := make([]byte, DiskSector)
	binary.LittleEndian.PutUint32(fsinfo[0:], 0x41615252)
	binary.LittleEndian.PutUint32(fsinfo[484:], 0x61417272)
	binary.LittleEndian.PutUint32(fsinfo[488:], uint32(clusters-8))
	binary.LittleEndian.PutUint32(fsinfo[492:], 3)
	binary.LittleEndian.PutUint32(fsinfo[508:], 0xAA550000)
	copy(part[DiskSector:2*DiskSector], fsinfo)
	copy(part[7*DiskSector:8*DiskSector], fsinfo)

	// --- FAT ---------------------------------------------------------
	fat := make([]byte, fatSectors*DiskSector)
	binary.LittleEndian.PutUint32(fat[0:], 0x0FFFFFF8)
	binary.LittleEndian.PutUint32(fat[4:], 0x0FFFFFFF)
	binary.LittleEndian.PutUint32(fat[8:], 0x0FFFFFFF) // root directory cluster 2
	nextCluster := 3

	alloc := func(data []byte) (int, error) {
		if len(data) == 0 {
			return 0, nil
		}
		clusterBytes := DiskSPC * DiskSector
		n := (len(data) + clusterBytes - 1) / clusterBytes
		first := nextCluster
		for i := range n {
			c := first + i
			value := uint32(0x0FFFFFFF)
			if i != n-1 {
				value = uint32(c + 1)
			}
			binary.LittleEndian.PutUint32(fat[c*4:], value)
		}
		nextCluster += n
		if nextCluster >= clusters+2 {
			return 0, fmt.Errorf("image is full")
		}
		for i := range n {
			off := (first - 2 + i) * clusterBytes
			chunk := make([]byte, clusterBytes)
			start := i * clusterBytes
			if start < len(data) {
				copy(chunk, data[start:])
			}
			copy(part[firstData*DiskSector+off:], chunk)
		}
		return first, nil
	}

	// Normalise destinations into DWIN_SET/.
	names := map[string][]byte{}
	for name, data := range files {
		name = strings.ReplaceAll(name, "\\", "/")
		name = strings.TrimLeft(name, "/")
		name = strings.TrimPrefix(name, "DWIN_SET/")
		names[name] = data
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)

	// Allocate data before the directories so their clusters are compact.
	type entry struct {
		name11  [11]byte
		cluster int
		size    int
	}
	var fileEntries []entry
	used := map[string]bool{}
	for _, name := range sorted {
		if strings.Contains(name, "/") {
			return fmt.Errorf("DWIN_SET image supports one directory level: %s", name)
		}
		short := diskShortName(name, used)
		cluster, err := alloc(names[name])
		if err != nil {
			return err
		}
		fileEntries = append(fileEntries, entry{diskName11(short), cluster, len(names[name])})
	}

	dirCluster := nextCluster
	binary.LittleEndian.PutUint32(fat[dirCluster*4:], 0x0FFFFFFF)
	nextCluster++

	clusterBytes := DiskSPC * DiskSector
	setBytes := make([]byte, clusterBytes)
	for i, e := range fileEntries {
		copy(setBytes[i*32:], diskEntry(e.name11, diskAttrFile, e.cluster, e.size))
	}
	root := make([]byte, clusterBytes)
	copy(root[0:32], diskEntry(diskLabel11(label), 0x08, 0, 0))
	copy(root[32:64], diskEntry(diskName11("DWIN_SET"), diskAttrDir, dirCluster, 0))
	copy(part[firstData*DiskSector:], root)
	dirOff := firstData*DiskSector + (dirCluster-2)*clusterBytes
	copy(part[dirOff:], setBytes)

	for i := range DiskFATs {
		start := (DiskReserved + i*fatSectors) * DiskSector
		copy(part[start:], fat)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, image, 0o644)
}

// ImageFromDWINSet packs a built DWIN_SET directory into a FAT32 image, skipping
// T5LCFG.CFG: LCD timing and touch bytes are panel-specific.
func ImageFromDWINSet(dwinSetDir, outPath string, sizeMB int) error {
	return ImageFromDWINSetOpts(dwinSetDir, outPath, sizeMB, false)
}

// ImageFromDWINSetOpts is ImageFromDWINSet with an explicit CFG decision. Pass
// includeCfg=true only when the build patched a vendor CFG from the same panel.
func ImageFromDWINSetOpts(dwinSetDir, outPath string, sizeMB int, includeCfg bool) error {
	entries, err := os.ReadDir(dwinSetDir)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dwinSetDir, entry.Name()))
		if err != nil {
			return err
		}
		if entry.Name() == "T5LCFG.CFG" && !includeCfg {
			continue
		}
		files[entry.Name()] = data
	}
	return MakeImage(outPath, files, sizeMB, "DWIN")
}

// fat32Geometry returns (fat sectors, data sectors) for the partition.
func fat32Geometry(totalSectors int) (int, int) {
	fat := 1
	for {
		clusters := (totalSectors - DiskReserved - DiskFATs*fat) / DiskSPC
		need := ((clusters+2)*4 + DiskSector - 1) / DiskSector
		if need <= fat {
			return fat, clusters * DiskSPC
		}
		fat = need
	}
}

// diskShortName builds an 8.3 upper-case name; collisions get a ~N suffix.
func diskShortName(name string, used map[string]bool) string {
	name = strings.ToUpper(name)
	base, ext := name, ""
	if i := strings.LastIndex(name, "."); i >= 0 {
		base, ext = name[:i], name[i+1:]
	}
	base = diskSanitize(base, true, 8)
	ext = diskSanitize(ext, false, 3)
	candidate := base
	if ext != "" {
		candidate = base + "." + ext
	}
	n := 1
	for used[candidate] {
		suffix := fmt.Sprintf("~%d", n)
		trimmed := base
		if len(trimmed) > 8-len(suffix) {
			trimmed = trimmed[:8-len(suffix)]
		}
		candidate = trimmed + suffix
		if ext != "" {
			candidate += "." + ext
		}
		n++
	}
	used[candidate] = true
	return candidate
}

func diskSanitize(s string, extra bool, limit int) string {
	var b strings.Builder
	for _, r := range s {
		ok := r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if extra && strings.ContainsRune("_$~!#%&'()-@^`{}", r) {
			ok = true
		}
		if ok && b.Len() < limit {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 && extra {
		return "FILE"
	}
	return b.String()
}

func diskEntry(name11 [11]byte, attr byte, cluster, size int) []byte {
	e := make([]byte, 32)
	copy(e[0:11], name11[:])
	e[11] = attr
	binary.LittleEndian.PutUint16(e[20:], uint16((cluster>>16)&0xFFFF))
	binary.LittleEndian.PutUint16(e[26:], uint16(cluster&0xFFFF))
	binary.LittleEndian.PutUint32(e[28:], uint32(size))
	return e
}

func diskName11(short string) [11]byte {
	var out [11]byte
	base, ext := short, ""
	if i := strings.LastIndex(short, "."); i >= 0 {
		base, ext = short[:i], short[i+1:]
	}
	copy(out[0:8], fmt.Sprintf("%-8s", base)[:8])
	copy(out[8:11], fmt.Sprintf("%-3s", ext)[:3])
	return out
}

func diskLabel(s string) []byte {
	label := make([]byte, 11)
	copy(label, strings.ToUpper(s))
	return label
}

func diskLabel11(s string) [11]byte {
	return diskName11(strings.ToUpper(s))
}
