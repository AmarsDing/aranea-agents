package pack

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"path"
	"sort"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"

	"gopkg.in/yaml.v3"
)

// WritePack 将内存模型打包为 tar.gz 写出。
func WritePack(p *Pack, w io.Writer) error {
	return writePack(p, w, time.Now().Unix(), false)
}

// WritePackDeterministic 使用固定归档元数据写出可复现的 tar.gz。
func WritePackDeterministic(p *Pack, w io.Writer) error {
	return writePack(p, w, 0, true)
}

func writePack(p *Pack, w io.Writer, modTime int64, deterministic bool) error {
	gzw := gzip.NewWriter(w)
	if deterministic {
		gzw.Header.ModTime = time.Unix(0, 0)
		gzw.Header.OS = 255
	}
	tw := tar.NewWriter(gzw)

	if err := writeYAMLFile(tw, manifestFile, p.Manifest, modTime); err != nil {
		_ = tw.Close()
		_ = gzw.Close()
		return apierror.Internal(apierror.DomainPack, "write manifest.yaml failed: %s", err.Error())
	}
	if p.Organization != nil {
		if err := writeYAMLFile(tw, taxonomyFile, p.Organization, modTime); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return apierror.Internal(apierror.DomainPack, "write taxonomy.yaml failed: %s", err.Error())
		}
	}

	agents := append([]AgentPackSpec(nil), p.Agents...)
	sort.Slice(agents, func(i, j int) bool { return agents[i].Key < agents[j].Key })
	for _, agent := range agents {
		name := agentsDir + agent.Key + ".yaml"
		if err := writeYAMLFile(tw, name, agent, modTime); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return apierror.Internal(apierror.DomainPack, "write %s failed: %s", name, err.Error())
		}
	}

	agentKeys := make([]string, 0, len(p.AgentFiles))
	for agentKey := range p.AgentFiles {
		agentKeys = append(agentKeys, agentKey)
	}
	sort.Strings(agentKeys)
	for _, agentKey := range agentKeys {
		files := p.AgentFiles[agentKey]
		names := make([]string, 0, len(files))
		for name := range files {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			path := agentsDir + agentKey + "/" + name
			if err := writeRawFile(tw, path, []byte(files[name]), modTime); err != nil {
				_ = tw.Close()
				_ = gzw.Close()
				return apierror.Internal(apierror.DomainPack, "write %s failed: %s", path, err.Error())
			}
		}
	}

	teams := append([]TeamPackSpec(nil), p.Teams...)
	sort.Slice(teams, func(i, j int) bool { return teams[i].Key < teams[j].Key })
	for _, team := range teams {
		name := teamsDir + team.Key + ".yaml"
		if err := writeYAMLFile(tw, name, team, modTime); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return apierror.Internal(apierror.DomainPack, "write %s failed: %s", name, err.Error())
		}
	}

	graphs := append([]GraphPackSpec(nil), p.Graphs...)
	sort.Slice(graphs, func(i, j int) bool { return graphs[i].ID < graphs[j].ID })
	for _, graph := range graphs {
		name := graphsDir + graph.ID + ".yaml"
		if err := writeYAMLFile(tw, name, graph, modTime); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return apierror.Internal(apierror.DomainPack, "write %s failed: %s", name, err.Error())
		}
	}

	if err := tw.Close(); err != nil {
		_ = gzw.Close()
		return apierror.Internal(apierror.DomainPack, "close tar writer failed: %s", err.Error())
	}
	if err := gzw.Close(); err != nil {
		return apierror.Internal(apierror.DomainPack, "close gzip writer failed: %s", err.Error())
	}
	return nil
}

func writeYAMLFile(tw *tar.Writer, name string, v any, modTime int64) error {
	data, err := yaml.Marshal(v)
	if err != nil {
		return apierror.Internal(apierror.DomainPack, "serialize %s failed: %s", name, err.Error())
	}
	return writeRawFile(tw, name, data, modTime)
}

func writeRawFile(tw *tar.Writer, name string, data []byte, modTime int64) error {
	name = strings.ReplaceAll(name, "\\", "/")
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) ||
		clean != name || strings.ContainsAny(name, ":\x00") {
		return apierror.BadRequest("PACK_ARCHIVE_PATH", "unsafe archive path %q", name)
	}
	hdr := &tar.Header{
		Name:     name,
		Mode:     0o644,
		Size:     int64(len(data)),
		ModTime:  time.Unix(modTime, 0).UTC(),
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}
