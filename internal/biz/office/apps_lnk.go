package office

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// ParsedShortcut 从 Windows .lnk / .url 快捷方式解析出的目标信息。
type ParsedShortcut struct {
	Name         string
	TargetPath   string
	LaunchArgs   string
	WorkingDir   string
	IconLocation string
	URL          string
	IsWeb        bool
}

// MS-SHLLINK 规范常量。
var lnkCLSID = [16]byte{0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}

const (
	lnkFlagHasTargetIDList = 1 << 0
	lnkFlagHasLinkInfo     = 1 << 1
	lnkFlagHasName         = 1 << 2
	lnkFlagHasRelativePath = 1 << 3
	lnkFlagHasWorkingDir   = 1 << 4
	lnkFlagHasArguments    = 1 << 5
	lnkFlagHasIconLocation = 1 << 6
	lnkFlagIsUnicode       = 1 << 7

	lnkBlockEnvTarget = 0xA0000001
	lnkBlockIconEnv   = 0xA0000007
)

// ShortcutDisplayName 根据快捷方式文件名推导展示名称（去除 .lnk/.url/.exe 后缀）。
func ShortcutDisplayName(filename string) string {
	base := filepath.Base(strings.TrimSpace(filename))
	// 兼容 Windows 路径在 Linux 上做 filepath.Base 的场景
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	ext := strings.ToLower(filepath.Ext(base))
	if ext == ".lnk" || ext == ".url" || ext == ".exe" || ext == ".bat" || ext == ".cmd" {
		base = strings.TrimSuffix(base, base[len(base)-len(ext):])
	}
	return strings.TrimSpace(base)
}

// ParseURLShortcut 解析 Windows Internet Shortcut (.url) INI 文件。
func ParseURLShortcut(filename string, data []byte) (*ParsedShortcut, error) {
	// 去除 UTF-8 BOM
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	sc := &ParsedShortcut{
		Name:  ShortcutDisplayName(filename),
		IsWeb: true,
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		switch key {
		case "URL":
			sc.URL = val
		case "ICONFILE":
			sc.IconLocation = val
		}
	}
	if sc.URL == "" {
		return nil, ErrAppShortcutParse
	}
	return sc, nil
}

// ParseLNK 纯 Go 解析 Windows Shell Link (.lnk) 二进制格式（MS-SHLLINK）。
// 提取 LocalBasePath / EnvironmentVariableDataBlock / WorkingDir / Arguments / IconLocation。
func ParseLNK(filename string, data []byte) (*ParsedShortcut, error) {
	if len(data) < 76 {
		return nil, ErrAppShortcutParse
	}
	headerSize := binary.LittleEndian.Uint32(data[0:4])
	if headerSize != 0x4C || !bytes.Equal(data[4:20], lnkCLSID[:]) {
		return nil, ErrAppShortcutParse
	}
	flags := binary.LittleEndian.Uint32(data[20:24])
	isUnicode := (flags & lnkFlagIsUnicode) != 0

	sc := &ParsedShortcut{
		Name: ShortcutDisplayName(filename),
	}

	pos := 76

	// 1. LinkTargetIDList
	if (flags & lnkFlagHasTargetIDList) != 0 {
		if pos+2 > len(data) {
			return sc, nil
		}
		idListSize := int(binary.LittleEndian.Uint16(data[pos : pos+2]))
		pos += 2 + idListSize
		if pos > len(data) {
			return sc, nil
		}
	}

	// 2. LinkInfo
	if (flags & lnkFlagHasLinkInfo) != 0 {
		if pos+4 > len(data) {
			return sc, nil
		}
		linkInfoSize := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		if linkInfoSize >= 28 && pos+linkInfoSize <= len(data) {
			parseLinkInfo(data[pos:pos+linkInfoSize], sc)
		}
		pos += linkInfoSize
		if pos > len(data) {
			return sc, nil
		}
	}

	// 3. StringData（按固定顺序）
	readStr := func() string {
		s, next := readCountedString(data, pos, isUnicode)
		pos = next
		return s
	}
	if (flags & lnkFlagHasName) != 0 {
		desc := readStr()
		if sc.Name == "" {
			sc.Name = strings.TrimSpace(desc)
		}
	}
	if (flags & lnkFlagHasRelativePath) != 0 {
		_ = readStr()
	}
	if (flags & lnkFlagHasWorkingDir) != 0 {
		sc.WorkingDir = strings.TrimSpace(readStr())
	}
	if (flags & lnkFlagHasArguments) != 0 {
		sc.LaunchArgs = strings.TrimSpace(readStr())
	}
	if (flags & lnkFlagHasIconLocation) != 0 {
		sc.IconLocation = strings.TrimSpace(readStr())
	}

	// 4. ExtraData blocks（环境变量目标路径 / 图标路径）
	for pos+4 <= len(data) {
		blockSize := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		if blockSize < 4 || pos+blockSize > len(data) {
			break
		}
		if blockSize >= 8 {
			sig := binary.LittleEndian.Uint32(data[pos+4 : pos+8])
			block := data[pos : pos+blockSize]
			switch sig {
			case lnkBlockEnvTarget:
				if p := parseEnvDataBlock(block); p != "" && sc.TargetPath == "" {
					sc.TargetPath = p
				}
			case lnkBlockIconEnv:
				if p := parseEnvDataBlock(block); p != "" && sc.IconLocation == "" {
					sc.IconLocation = p
				}
			}
		}
		pos += blockSize
	}

	return sc, nil
}

func parseLinkInfo(buf []byte, sc *ParsedShortcut) {
	if len(buf) < 28 {
		return
	}
	headerSize := int(binary.LittleEndian.Uint32(buf[4:8]))
	infoFlags := binary.LittleEndian.Uint32(buf[8:12])
	if (infoFlags & 0x01) == 0 {
		// VolumeIDAndLocalBasePath 未设置
		return
	}

	var localBase, commonSuffix string
	// 优先读取 Unicode 偏移（HeaderSize >= 0x24 时存在）
	if headerSize >= 0x24 && len(buf) >= 36 {
		localBaseUniOff := int(binary.LittleEndian.Uint32(buf[28:32]))
		commonSuffixUniOff := int(binary.LittleEndian.Uint32(buf[32:36]))
		if localBaseUniOff > 0 && localBaseUniOff < len(buf) {
			localBase = readNullUTF16LE(buf[localBaseUniOff:])
		}
		if commonSuffixUniOff > 0 && commonSuffixUniOff < len(buf) {
			commonSuffix = readNullUTF16LE(buf[commonSuffixUniOff:])
		}
	}
	if localBase == "" {
		localBaseOff := int(binary.LittleEndian.Uint32(buf[16:20]))
		if localBaseOff > 0 && localBaseOff < len(buf) {
			localBase = readNullASCII(buf[localBaseOff:])
		}
	}
	if commonSuffix == "" {
		commonSuffixOff := int(binary.LittleEndian.Uint32(buf[24:28]))
		if commonSuffixOff > 0 && commonSuffixOff < len(buf) {
			commonSuffix = readNullASCII(buf[commonSuffixOff:])
		}
	}
	if localBase != "" {
		if commonSuffix != "" {
			sc.TargetPath = strings.TrimRight(localBase, `\`) + `\` + strings.TrimLeft(commonSuffix, `\`)
		} else {
			sc.TargetPath = localBase
		}
	}
}

func parseEnvDataBlock(block []byte) string {
	// 4 bytes size + 4 bytes sig + 260 bytes ANSI + 520 bytes UTF-16LE = 788 bytes
	if len(block) >= 788 {
		if uni := readNullUTF16LE(block[268:788]); uni != "" {
			return uni
		}
	}
	if len(block) >= 268 {
		return readNullASCII(block[8:268])
	}
	return ""
}

func readCountedString(data []byte, pos int, isUnicode bool) (string, int) {
	if pos+2 > len(data) {
		return "", len(data)
	}
	count := int(binary.LittleEndian.Uint16(data[pos : pos+2]))
	pos += 2
	if isUnicode {
		byteLen := count * 2
		if pos+byteLen > len(data) {
			return "", len(data)
		}
		u16 := make([]uint16, count)
		for i := 0; i < count; i++ {
			u16[i] = binary.LittleEndian.Uint16(data[pos+i*2 : pos+i*2+2])
		}
		return string(utf16.Decode(u16)), pos + byteLen
	}
	if pos+count > len(data) {
		return "", len(data)
	}
	return string(data[pos : pos+count]), pos + count
}

func readNullASCII(buf []byte) string {
	idx := bytes.IndexByte(buf, 0)
	if idx < 0 {
		idx = len(buf)
	}
	return strings.TrimSpace(string(buf[:idx]))
}

func readNullUTF16LE(buf []byte) string {
	u16 := make([]uint16, 0, len(buf)/2)
	for i := 0; i+1 < len(buf); i += 2 {
		v := binary.LittleEndian.Uint16(buf[i : i+2])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	return strings.TrimSpace(string(utf16.Decode(u16)))
}
