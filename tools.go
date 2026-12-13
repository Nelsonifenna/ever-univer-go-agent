package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxFileBytes  = 256 * 1024
	maxListItems  = 500
	maxEditBytes  = 256 * 1024
	toolRootLabel = "practice directory"
)

// FileTools implements read_file, list_files, and edit_file.
//
// Safety rule: every path must stay inside Root, including after resolving
// symbolic links. The model never receives a general shell tool.
type FileTools struct {
	Root string
}

func NewFileTools(root string) (*FileTools, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("practice directory %q: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("practice directory %q is not a directory", root)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	return &FileTools{Root: resolved}, nil
}

func (f *FileTools) Definitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "read_file",
			Description: "Read the contents of a text file inside the practice directory. Use a relative path such as sample.txt or notes/todo.md. Do not use this for directories.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative path of the file inside the practice directory.",
					},
				},
				"required":             []string{"path"},
				"additionalProperties": false,
			},
			Function: f.readFile,
		},
		{
			Name:        "list_files",
			Description: "List files and directories inside the practice directory, recursively. Use path \".\" for the whole practice directory, or a relative subdirectory path.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative directory path. Defaults to \".\" when omitted or empty.",
					},
				},
				"additionalProperties": false,
			},
			Function: f.listFiles,
		},
		{
			Name:        "edit_file",
			Description: "Edit a text file inside the practice directory by replacing one exact occurrence of old_str with new_str. old_str must match exactly once. To create a new file, use an empty old_str and put the full file contents in new_str.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative path of the file inside the practice directory.",
					},
					"old_str": map[string]any{
						"type":        "string",
						"description": "Exact text to replace. Must occur exactly once. Use an empty string only to create a new file.",
					},
					"new_str": map[string]any{
						"type":        "string",
						"description": "Replacement text, or the full contents for a new file.",
					},
				},
				"required":             []string{"path", "old_str", "new_str"},
				"additionalProperties": false,
			},
			Function: f.editFile,
		},
	}
}

type readFileInput struct {
	Path string `json:"path"`
}

type listFilesInput struct {
	Path string `json:"path"`
}

type editFileInput struct {
	Path   string `json:"path"`
	OldStr string `json:"old_str"`
	NewStr string `json:"new_str"`
}

func decodeToolInput(raw json.RawMessage, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid tool input: %w", err)
	}
	return nil
}

func (f *FileTools) readFile(raw json.RawMessage) (string, error) {
	var input readFileInput
	if err := decodeToolInput(raw, &input); err != nil {
		return "", err
	}
	path, err := f.resolveExisting(input.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", input.Path)
	}
	if info.Size() > maxFileBytes {
		return "", fmt.Errorf("%q is too large to read safely (%d bytes, limit %d)", input.Path, info.Size(), maxFileBytes)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if bytes.Contains(content, []byte{0}) {
		return "", fmt.Errorf("%q appears to be a binary file", input.Path)
	}
	return string(content), nil
}

func (f *FileTools) listFiles(raw json.RawMessage) (string, error) {
	var input listFilesInput
	if len(raw) > 0 {
		if err := decodeToolInput(raw, &input); err != nil {
			return "", err
		}
	}
	if strings.TrimSpace(input.Path) == "" {
		input.Path = "."
	}
	start, err := f.resolveExisting(input.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(start)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", input.Path)
	}

	var entries []string
	err = filepath.WalkDir(start, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == start {
			return nil
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(f.Root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			entries = append(entries, rel+" (symlink, not followed)")
		case entry.IsDir():
			entries = append(entries, rel+"/")
		default:
			entries = append(entries, rel)
		}
		if len(entries) > maxListItems {
			return fmt.Errorf("too many entries to list safely (limit %d)", maxListItems)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(entries)
	encoded, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func (f *FileTools) editFile(raw json.RawMessage) (string, error) {
	var input editFileInput
	if err := decodeToolInput(raw, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.Path) == "" || input.Path == "." {
		return "", fmt.Errorf("path must name a file inside the %s", toolRootLabel)
	}
	if input.OldStr == input.NewStr {
		return "", fmt.Errorf("old_str and new_str must be different")
	}
	if len(input.NewStr) > maxEditBytes {
		return "", fmt.Errorf("new_str is too large (%d bytes, limit %d)", len(input.NewStr), maxEditBytes)
	}

	path, err := f.resolveForWrite(input.Path)
	if err != nil {
		return "", err
	}

	info, statErr := os.Stat(path)
	if statErr != nil {
		if !os.IsNotExist(statErr) {
			return "", statErr
		}
		if input.OldStr != "" {
			return "", fmt.Errorf("%q does not exist; use an empty old_str to create it", input.Path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		// Re-check the parent after creating directories, in case a path
		// component was a symbolic link.
		if _, err := f.resolveExisting(filepath.ToSlash(mustRel(f.Root, filepath.Dir(path)))); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(input.NewStr), 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("OK: created %s", filepath.ToSlash(input.Path)), nil
	}

	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", input.Path)
	}
	if input.OldStr == "" {
		return "", fmt.Errorf("%q already exists; old_str must contain the exact text to replace", input.Path)
	}
	if info.Size() > maxFileBytes {
		return "", fmt.Errorf("%q is too large to edit safely (%d bytes, limit %d)", input.Path, info.Size(), maxFileBytes)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if bytes.Contains(content, []byte{0}) {
		return "", fmt.Errorf("%q appears to be a binary file", input.Path)
	}

	oldContent := string(content)
	count := strings.Count(oldContent, input.OldStr)
	if count == 0 {
		return "", fmt.Errorf("old_str was not found in %q", input.Path)
	}
	if count > 1 {
		return "", fmt.Errorf("old_str occurs %d times in %q; include more surrounding text so it matches exactly once", count, input.Path)
	}

	newContent := strings.Replace(oldContent, input.OldStr, input.NewStr, 1)
	if err := os.WriteFile(path, []byte(newContent), info.Mode().Perm()); err != nil {
		return "", err
	}
	return fmt.Sprintf("OK: edited %s", filepath.ToSlash(input.Path)), nil
}

// resolveExisting resolves a relative path that must already exist and must
// stay inside Root after symbolic links are resolved.
func (f *FileTools) resolveExisting(rel string) (string, error) {
	joined, err := f.joinRelative(rel)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", err
	}
	if !within(f.Root, resolved) {
		return "", fmt.Errorf("path %q escapes the %s", rel, toolRootLabel)
	}
	return resolved, nil
}

// resolveForWrite resolves a relative path that may not exist yet. The
// nearest existing parent must stay inside Root after resolving symlinks.
func (f *FileTools) resolveForWrite(rel string) (string, error) {
	joined, err := f.joinRelative(rel)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(joined)
	for {
		if _, err := os.Stat(parent); err == nil {
			resolvedParent, err := filepath.EvalSymlinks(parent)
			if err != nil {
				return "", err
			}
			if !within(f.Root, resolvedParent) {
				return "", fmt.Errorf("path %q escapes the %s", rel, toolRootLabel)
			}
			break
		}
		next := filepath.Dir(parent)
		if next == parent {
			return "", fmt.Errorf("cannot resolve parent directory for %q", rel)
		}
		parent = next
	}
	return joined, nil
}

func (f *FileTools) joinRelative(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", fmt.Errorf("path is required")
	}
	if strings.ContainsRune(rel, '\x00') {
		return "", fmt.Errorf("path contains a NUL byte")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q must be relative to the %s", rel, toolRootLabel)
	}
	joined := filepath.Join(f.Root, filepath.Clean(rel))
	if !within(f.Root, joined) {
		return "", fmt.Errorf("path %q escapes the %s", rel, toolRootLabel)
	}
	return joined, nil
}

func within(root, path string) bool {
	if path == root {
		return true
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func mustRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "."
	}
	return rel
}
