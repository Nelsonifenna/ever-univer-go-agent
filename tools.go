package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxFileBytes  = 256 * 1024
	maxListItems  = 500
	maxEditBytes  = 256 * 1024
	toolRootLabel = "practice directory"
)

// FileTools implements read_file, list_files, and edit_file.
//
// Safety rules:
//   - Paths are relative and must stay inside Root after symlink resolution.
//   - edit_file refuses symlinked targets, including dangling symlinks.
//   - Sensitive paths such as .env, .git, and private keys are denied.
//   - There is no shell tool.
//
// Anything readable under Root may be sent to the model provider as a tool
// result, so Root should be a small practice directory, not a home folder.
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
	if resolved == string(filepath.Separator) {
		return nil, fmt.Errorf("refusing to use the filesystem root as the practice directory")
	}
	if home, err := os.UserHomeDir(); err == nil {
		if resolvedHome, err := filepath.EvalSymlinks(home); err == nil && resolved == resolvedHome {
			return nil, fmt.Errorf("refusing to use your home directory as the practice directory; choose a small project or practice folder")
		}
	}
	return &FileTools{Root: resolved}, nil
}

func (f *FileTools) Definitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "read_file",
			Description: "Read the contents of a text file inside the practice directory. Use a relative path such as sample.txt or notes/todo.md. Do not use this for directories or sensitive files.",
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
			Description: "List files and directories inside the practice directory, recursively. Sensitive files are omitted. Use path \".\" for the whole practice directory, or a relative subdirectory path.",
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
			Description: "Edit a text file inside the practice directory by replacing one exact occurrence of old_str with new_str. old_str must match exactly once. To create a new file, use an empty old_str and put the full file contents in new_str. Symlinked and sensitive files cannot be edited.",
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
	Path *string `json:"path"`
}

type listFilesInput struct {
	Path *string `json:"path"`
}

type editFileInput struct {
	Path   *string `json:"path"`
	OldStr *string `json:"old_str"`
	NewStr *string `json:"new_str"`
}

func decodeToolInput(raw json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage(`{}`)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid tool input: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("invalid tool input: trailing data after JSON object")
	}
	return nil
}

func (f *FileTools) readFile(raw json.RawMessage) (string, error) {
	var input readFileInput
	if err := decodeToolInput(raw, &input); err != nil {
		return "", err
	}
	if input.Path == nil || strings.TrimSpace(*input.Path) == "" {
		return "", fmt.Errorf("path is required")
	}
	path, err := f.resolveExisting(*input.Path)
	if err != nil {
		return "", err
	}
	content, err := readTextFileLimited(path, *input.Path)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

func (f *FileTools) listFiles(raw json.RawMessage) (string, error) {
	var input listFilesInput
	if err := decodeToolInput(raw, &input); err != nil {
		return "", err
	}
	requested := "."
	if input.Path != nil && strings.TrimSpace(*input.Path) != "" {
		requested = *input.Path
	}
	start, err := f.resolveExisting(requested)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(start)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", requested)
	}

	entries := []string{}
	truncated := false
	err = filepath.WalkDir(start, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == start {
			return nil
		}
		rel, err := filepath.Rel(f.Root, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if isSensitiveRelPath(relSlash) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if len(entries) >= maxListItems {
			truncated = true
			return filepath.SkipAll
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			entries = append(entries, relSlash+" (symlink, not followed)")
		case entry.IsDir():
			entries = append(entries, relSlash+"/")
		default:
			entries = append(entries, relSlash)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(entries)
	if truncated {
		entries = append(entries, fmt.Sprintf("... truncated after %d entries; list a subdirectory to narrow the result", maxListItems))
	}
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
	if input.Path == nil || input.OldStr == nil || input.NewStr == nil {
		return "", fmt.Errorf("path, old_str, and new_str are all required")
	}
	pathArg := strings.TrimSpace(*input.Path)
	oldStr := *input.OldStr
	newStr := *input.NewStr
	if pathArg == "" || pathArg == "." {
		return "", fmt.Errorf("path must name a file inside the %s", toolRootLabel)
	}
	if oldStr == newStr {
		return "", fmt.Errorf("old_str and new_str must be different")
	}
	if len(oldStr) > maxEditBytes || len(newStr) > maxEditBytes {
		return "", fmt.Errorf("edit text is too large (limit %d bytes)", maxEditBytes)
	}
	if !utf8.ValidString(newStr) {
		return "", fmt.Errorf("new_str must be valid UTF-8 text")
	}

	path, err := f.resolveForWrite(pathArg)
	if err != nil {
		return "", err
	}

	info, statErr := os.Lstat(path)
	if statErr != nil {
		if !os.IsNotExist(statErr) {
			return "", statErr
		}
		if oldStr != "" {
			return "", fmt.Errorf("%q does not exist; use an empty old_str to create it", pathArg)
		}
		return f.createFile(path, pathArg, newStr)
	}

	if info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%q is a symbolic link; edit_file refuses symlinked targets", pathArg)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", pathArg)
	}
	if oldStr == "" {
		return "", fmt.Errorf("%q already exists; old_str must contain the exact text to replace", pathArg)
	}

	// Resolve the final target as a second check. The Lstat above already
	// rejects a symlinked final component; this also catches a parent path
	// that resolves outside the root.
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !within(f.Root, resolved) {
		return "", fmt.Errorf("path %q escapes the %s", pathArg, toolRootLabel)
	}
	if rel, err := filepath.Rel(f.Root, resolved); err == nil && isSensitiveRelPath(filepath.ToSlash(rel)) {
		return "", fmt.Errorf("path %q is a sensitive file and cannot be accessed by tools", pathArg)
	}

	content, err := readTextFileLimited(resolved, pathArg)
	if err != nil {
		return "", err
	}
	oldContent := string(content)
	count := strings.Count(oldContent, oldStr)
	if count == 0 {
		return "", fmt.Errorf("old_str was not found in %q", pathArg)
	}
	if count > 1 {
		return "", fmt.Errorf("old_str occurs %d times in %q; include more surrounding text so it matches exactly once", count, pathArg)
	}

	newContent := strings.Replace(oldContent, oldStr, newStr, 1)
	if err := writeFileAtomic(resolved, []byte(newContent), info.Mode().Perm()); err != nil {
		return "", err
	}
	return fmt.Sprintf("OK: edited %s", filepath.ToSlash(pathArg)), nil
}

func (f *FileTools) createFile(path, pathArg, content string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	// Re-check the parent after creating directories, in case a path
	// component was a symbolic link.
	parentRel := mustRel(f.Root, filepath.Dir(path))
	if _, err := f.resolveExisting(filepath.ToSlash(parentRel)); err != nil {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := file.WriteString(content); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return fmt.Sprintf("OK: created %s", filepath.ToSlash(pathArg)), nil
}

func readTextFileLimited(path, displayPath string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a regular file", displayPath)
	}
	content, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxFileBytes {
		return nil, fmt.Errorf("%q is too large to read safely (limit %d bytes)", displayPath, maxFileBytes)
	}
	if bytes.Contains(content, []byte{0}) || !utf8.Valid(content) {
		return nil, fmt.Errorf("%q appears to be a binary or non-UTF-8 file", displayPath)
	}
	return content, nil
}

func writeFileAtomic(path string, content []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".agent-edit-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(perm); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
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
	if resolvedRel, err := filepath.Rel(f.Root, resolved); err == nil && isSensitiveRelPath(filepath.ToSlash(resolvedRel)) {
		return "", fmt.Errorf("path %q is a sensitive file and cannot be accessed by tools", rel)
	}
	return resolved, nil
}

// resolveForWrite resolves a relative path that may not exist yet. The
// nearest existing parent must stay inside Root after resolving symlinks.
// The caller must still Lstat the final component before writing.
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
	clean := filepath.Clean(rel)
	if clean != "." && isSensitiveRelPath(filepath.ToSlash(clean)) {
		return "", fmt.Errorf("path %q is a sensitive file and cannot be accessed by tools", rel)
	}
	joined := filepath.Join(f.Root, clean)
	if !within(f.Root, joined) {
		return "", fmt.Errorf("path %q escapes the %s", rel, toolRootLabel)
	}
	return joined, nil
}

// isSensitiveRelPath reports whether a slash-separated relative path points
// at credentials, VCS internals, or private keys. .env.example is allowed
// because it should contain names only, never values.
func isSensitiveRelPath(rel string) bool {
	rel = strings.Trim(rel, "/")
	if rel == "" || rel == "." {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		lower := strings.ToLower(part)
		switch lower {
		case ".git", ".ssh", ".gnupg", ".aws", ".azure", ".kube":
			return true
		}
	}
	base := strings.ToLower(parts[len(parts)-1])
	if base == ".env.example" {
		return false
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") || base == ".envrc" {
		return true
	}
	switch base {
	case ".netrc", ".npmrc", ".pypirc", "credentials", "credentials.json",
		"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa":
		return true
	}
	for _, suffix := range []string{".pem", ".key", ".p12", ".pfx", ".keystore"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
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
