package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	pathpkg "path"
	"path/filepath"
	"strings"

	"aranea-agents/pkg/apierror"

	"gopkg.in/yaml.v3"
)

const (
	manifestFile = "manifest.yaml"
	taxonomyFile = "taxonomy.yaml"
	agentsDir    = "agents/"
	teamsDir     = "teams/"
	graphsDir    = "graphs/"

	// 安全限制常量
	MaxTarEntries       = 5000              // 单个 Pack 最多 5000 个 tar/fs 条目（agency-pack 239 agents × 7 files ≈ 1700）
	MaxEntrySize  int64 = 10 * 1024 * 1024  // 单个条目最大 10MB
	MaxTotalSize  int64 = 200 * 1024 * 1024 // Pack 解压后总大小上限 200MB
	MaxPackSize         = 200 * 1024 * 1024 // Pack 原始文件大小上限 200MB
)

// parsePackEntry 解析单个 Pack 条目并写入内存模型。
// relPath 是相对于 Pack 根目录的路径，data 是文件内容。
func parsePackEntry(relPath string, data []byte, p *Pack) error {
	switch {
	case relPath == manifestFile:
		if err := yaml.Unmarshal(data, &p.Manifest); err != nil {
			return apierror.BadRequest(apierror.DomainPack, "parse manifest.yaml failed: %s", err.Error())
		}
	case relPath == taxonomyFile:
		var spec OrganizationPackSpec
		if err := yaml.Unmarshal(data, &spec); err != nil {
			return apierror.BadRequest(apierror.DomainPack, "parse taxonomy.yaml failed: %s", err.Error())
		}
		p.Organization = &spec
	case strings.HasPrefix(relPath, agentsDir) && strings.HasSuffix(relPath, ".yaml"):
		var spec AgentPackSpec
		if err := yaml.Unmarshal(data, &spec); err != nil {
			return apierror.BadRequest(apierror.DomainPack, "parse %s failed: %s", relPath, err.Error())
		}
		p.Agents = append(p.Agents, spec)
	case strings.HasPrefix(relPath, agentsDir) && !strings.HasSuffix(relPath, ".yaml"):
		// Agent 文件（如 agents/go-senior-general/IDENTITY.md）
		parts := strings.SplitN(strings.TrimPrefix(relPath, agentsDir), "/", 2)
		if len(parts) == 2 {
			agentKey := parts[0]
			fileName := parts[1]
			if p.AgentFiles[agentKey] == nil {
				p.AgentFiles[agentKey] = make(map[string]string)
			}
			p.AgentFiles[agentKey][fileName] = string(data)
		}
	case strings.HasPrefix(relPath, teamsDir) && strings.HasSuffix(relPath, ".yaml"):
		var spec TeamPackSpec
		if err := yaml.Unmarshal(data, &spec); err != nil {
			return apierror.BadRequest(apierror.DomainPack, "parse %s failed: %s", relPath, err.Error())
		}
		p.Teams = append(p.Teams, spec)
	case strings.HasPrefix(relPath, graphsDir) && strings.HasSuffix(relPath, ".yaml"):
		var spec GraphPackSpec
		if err := yaml.Unmarshal(data, &spec); err != nil {
			return apierror.BadRequest(apierror.DomainPack, "parse %s failed: %s", relPath, err.Error())
		}
		p.Graphs = append(p.Graphs, spec)
	}
	return nil
}

// validatePackManifest 校验 Pack 的 manifest 必填字段。
func validatePackManifest(p *Pack) error {
	if p.Manifest.APIVersion == "" {
		return apierror.BadRequest(apierror.DomainPack, "manifest.yaml missing api_version")
	}
	if p.Manifest.Kind == "" {
		return apierror.BadRequest(apierror.DomainPack, "manifest.yaml missing kind")
	}
	return nil
}

type packReadLimits struct {
	maxTotal   int64
	maxEntry   int64
	maxEntries int
}

var errPackDecompressedLimit = errors.New("pack decompressed size exceeds limit")

func ReadPack(r io.Reader) (*Pack, error) {
	return readCompressedPack(r, MaxPackSize)
}

func readCompressedPack(r io.Reader, maxCompressed int64) (*Pack, error) {
	compressed, err := io.ReadAll(io.LimitReader(r, maxCompressed+1))
	if err != nil {
		return nil, apierror.BadRequest(apierror.DomainPack, "read pack failed: %s", err.Error())
	}
	if int64(len(compressed)) > maxCompressed {
		return nil, apierror.BadRequest(apierror.DomainPack, "compressed pack size exceeds limit %d", maxCompressed)
	}
	return readPackLimited(bytes.NewReader(compressed), packReadLimits{
		maxTotal:   MaxTotalSize,
		maxEntry:   MaxEntrySize,
		maxEntries: MaxTarEntries,
	})
}

func readPackLimited(r io.Reader, limits packReadLimits) (*Pack, error) {
	gzr, err := gzip.NewReader(r)
	if err != nil {
		return nil, apierror.BadRequest(apierror.DomainPack, "gzip decompression failed: %s", err.Error())
	}
	defer gzr.Close()

	tr := tar.NewReader(&limitedCountingReader{reader: gzr, limit: limits.maxTotal})
	p := &Pack{AgentFiles: make(map[string]map[string]string)}
	entryCount := 0
	var declaredTotal int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if errors.Is(err, errPackDecompressedLimit) {
				return nil, apierror.BadRequest(apierror.DomainPack, "decompressed pack size exceeds limit %d", limits.maxTotal)
			}
			return nil, apierror.BadRequest(apierror.DomainPack, "read tar entry failed: %s", err.Error())
		}
		entryCount++
		if entryCount > limits.maxEntries {
			return nil, apierror.BadRequest(apierror.DomainPack, "tar entry count exceeds limit %d", limits.maxEntries)
		}
		cleanName, err := cleanPackEntryPath(hdr.Name)
		if err != nil {
			return nil, apierror.BadRequest(apierror.DomainPack, "%s", err.Error())
		}
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeRegA:
		case tar.TypeDir:
			continue
		default:
			return nil, apierror.BadRequest(apierror.DomainPack, "entry %s has unsupported type %d", hdr.Name, hdr.Typeflag)
		}
		if hdr.Size < 0 || hdr.Size > limits.maxEntry {
			return nil, apierror.BadRequest(apierror.DomainPack, "entry %s size %d exceeds limit %d", hdr.Name, hdr.Size, limits.maxEntry)
		}
		declaredTotal += hdr.Size
		if declaredTotal > limits.maxTotal {
			return nil, apierror.BadRequest(apierror.DomainPack, "decompressed pack size exceeds limit %d", limits.maxTotal)
		}
		data, err := io.ReadAll(io.LimitReader(tr, limits.maxEntry+1))
		if err != nil {
			if errors.Is(err, errPackDecompressedLimit) {
				return nil, apierror.BadRequest(apierror.DomainPack, "decompressed pack size exceeds limit %d", limits.maxTotal)
			}
			return nil, apierror.BadRequest(apierror.DomainPack, "read %s content failed: %s", hdr.Name, err.Error())
		}
		if int64(len(data)) > limits.maxEntry {
			return nil, apierror.BadRequest(apierror.DomainPack, "entry %s content exceeds size limit", hdr.Name)
		}
		if err := parsePackEntry(cleanName, data, p); err != nil {
			return nil, err
		}
	}
	if err := validatePackManifest(p); err != nil {
		return nil, err
	}
	return p, nil
}

type limitedCountingReader struct {
	reader io.Reader
	limit  int64
	total  int64
}

func (r *limitedCountingReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.total >= r.limit {
		var one [1]byte
		n, err := r.reader.Read(one[:])
		if n > 0 {
			return 0, errPackDecompressedLimit
		}
		return 0, err
	}
	if remaining := r.limit - r.total; int64(len(p)) > remaining {
		p = p[:remaining]
	}
	n, err := r.reader.Read(p)
	r.total += int64(n)
	return n, err
}

func cleanPackEntryPath(name string) (string, error) {
	if name == "" || strings.Contains(name, `\`) || strings.Contains(name, "..") {
		return "", fmt.Errorf("entry path contains illegal traversal: %s", name)
	}
	clean := pathpkg.Clean(name)
	if clean == "." || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("entry path is illegal: %s", name)
	}
	return clean, nil
}

// ReadPackFromFS 从 fs.FS（如 embed.FS）读取 .arpack 目录结构并解析为内存模型。
// root 是 fs.FS 中 Pack 目录的根路径（如 "builtin-templates"）。
func ReadPackFromFS(fsys fs.FS, root string) (*Pack, error) {
	return readPackFromFSLimited(fsys, root, MaxEntrySize, MaxTotalSize, MaxTarEntries)
}

func readPackFromFSLimited(fsys fs.FS, root string, maxEntry, maxTotal int64, maxEntries int) (*Pack, error) {
	if !fs.ValidPath(root) {
		return nil, apierror.BadRequest(apierror.DomainPack, "invalid pack root %q", root)
	}
	p := &Pack{AgentFiles: make(map[string]map[string]string)}
	entryCount := 0
	var total int64
	err := fs.WalkDir(fsys, root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		entryCount++
		if entryCount > maxEntries {
			return apierror.BadRequest(apierror.DomainPack, "fs entry count exceeds limit %d", maxEntries)
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return apierror.BadRequest(apierror.DomainPack, "fs entry %s is a symlink", path)
		}
		info, err := entry.Info()
		if err != nil {
			return apierror.Internal(apierror.DomainPack, "stat %s failed: %s", path, err.Error())
		}
		if !info.Mode().IsRegular() {
			return apierror.BadRequest(apierror.DomainPack, "fs entry %s is not a regular file", path)
		}
		if info.Size() > maxEntry {
			return apierror.BadRequest(apierror.DomainPack, "entry %s size %d exceeds limit %d", path, info.Size(), maxEntry)
		}
		total += info.Size()
		if total > maxTotal {
			return apierror.BadRequest(apierror.DomainPack, "fs pack size exceeds limit %d", maxTotal)
		}
		file, err := fsys.Open(path)
		if err != nil {
			return apierror.Internal(apierror.DomainPack, "open %s failed: %s", path, err.Error())
		}
		data, readErr := io.ReadAll(io.LimitReader(file, maxEntry+1))
		closeErr := file.Close()
		if readErr != nil {
			return apierror.Internal(apierror.DomainPack, "read %s failed: %s", path, readErr.Error())
		}
		if closeErr != nil {
			return apierror.Internal(apierror.DomainPack, "close %s failed: %s", path, closeErr.Error())
		}
		if int64(len(data)) > maxEntry {
			return apierror.BadRequest(apierror.DomainPack, "entry %s content exceeds size limit", path)
		}
		relPath := path
		if root != "." {
			relPath = strings.TrimPrefix(path, root+"/")
		}
		relPath = filepath.ToSlash(relPath)
		return parsePackEntry(relPath, data, p)
	})
	if err != nil {
		return nil, err
	}
	if err := validatePackManifest(p); err != nil {
		return nil, err
	}
	return p, nil
}
