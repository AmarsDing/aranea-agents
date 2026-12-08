package file

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"aranea-agents/internal/tools/file/fileref"
	"trpc.group/trpc-go/trpc-agent-go/tool"
	"trpc.group/trpc-go/trpc-agent-go/tool/function"
)

type copyFileRequest struct {
	SourceFile string `json:"source_file" jsonschema:"description=Relative source file path under base_directory to copy from"`
	DestFile   string `json:"dest_file" jsonschema:"description=Relative destination file path under base_directory to copy to"`
	Overwrite  bool   `json:"overwrite" jsonschema:"description=Whether to replace dest_file if it already exists (default false)"`
}

type copyFileResponse struct {
	BaseDirectory string `json:"base_directory"`
	SourceFile    string `json:"source_file"`
	FileName      string `json:"file_name"`
	BytesCopied   int64  `json:"bytes_copied"`
	Message       string `json:"message"`
}

func (f *fileToolSet) copyFile(
	ctx context.Context,
	req *copyFileRequest,
) (*copyFileResponse, error) {
	baseDir := f.effectiveBaseDir(ctx)
	rsp := &copyFileResponse{
		BaseDirectory: baseDir,
		SourceFile:    req.SourceFile,
		FileName:      req.DestFile,
	}
	if ref, err := fileref.Parse(req.SourceFile); err != nil || ref.Scheme != "" {
		if err == nil {
			err = fmt.Errorf("copy_file does not support %s:// refs", ref.Scheme)
		}
		rsp.Message = fmt.Sprintf("Error: %v", err)
		return rsp, err
	}
	if ref, err := fileref.Parse(req.DestFile); err != nil || ref.Scheme != "" {
		if err == nil {
			err = fmt.Errorf("copy_file does not support %s:// refs", ref.Scheme)
		}
		rsp.Message = fmt.Sprintf("Error: %v", err)
		return rsp, err
	}
	srcPath, err := f.resolvePathCtx(ctx, req.SourceFile)
	if err != nil {
		rsp.Message = fmt.Sprintf("Error: invalid source_file: %v", err)
		return rsp, err
	}
	dstPath, err := f.resolvePathCtx(ctx, req.DestFile)
	if err != nil {
		rsp.Message = fmt.Sprintf("Error: invalid dest_file: %v", err)
		return rsp, err
	}
	if srcPath == dstPath {
		err := fmt.Errorf("source_file and dest_file are identical: %s", req.DestFile)
		rsp.Message = fmt.Sprintf("Error: %v", err)
		return rsp, err
	}
	st, err := os.Stat(srcPath)
	if err != nil {
		rsp.Message = fmt.Sprintf("Error: cannot stat source_file '%s': %v", req.SourceFile, err)
		return rsp, fmt.Errorf("stat source_file '%s': %w", req.SourceFile, err)
	}
	if st.IsDir() {
		err := fmt.Errorf("source_file '%s' is a directory", req.SourceFile)
		rsp.Message = fmt.Sprintf("Error: %v", err)
		return rsp, err
	}
	if !req.Overwrite {
		if _, err := os.Stat(dstPath); err == nil {
			err := fmt.Errorf("file exists and overwrite=false: %s", req.DestFile)
			rsp.Message = fmt.Sprintf("Error: %v", err)
			return rsp, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), f.createDirMode); err != nil {
		rsp.Message = fmt.Sprintf("Error: cannot create directory: %v", err)
		return rsp, fmt.Errorf("error creating directory: %w", err)
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		rsp.Message = fmt.Sprintf("Error: cannot read source_file '%s': %v", req.SourceFile, err)
		return rsp, fmt.Errorf("reading source_file '%s': %w", req.SourceFile, err)
	}
	if err := os.WriteFile(dstPath, data, f.createFileMode); err != nil {
		rsp.Message = fmt.Sprintf("Error: cannot write dest_file '%s': %v", req.DestFile, err)
		return rsp, fmt.Errorf("writing dest_file '%s': %w", req.DestFile, err)
	}
	f.storeFileViewFromDisk(ctx, dstPath)
	rsp.BytesCopied = int64(len(data))
	rsp.Message = fmt.Sprintf("Successfully copied %s to %s (%d bytes)", req.SourceFile, req.DestFile, len(data))
	return rsp, nil
}

func (f *fileToolSet) copyFileTool() tool.CallableTool {
	return function.NewFunctionTool(
		f.copyFile,
		function.WithName("copy_file"),
		function.WithDescription(
			"Copy an existing file under base_directory to a new relative path without rewriting its contents (optional overwrite, default false).",
		),
	)
}
