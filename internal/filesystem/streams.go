package filesystem

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const writeBufferSize = 256 * 1024

type FileReader struct {
	File   *os.File
	closed bool
}

func (fr *FileReader) Read(p []byte) (int, error) {
	return fr.File.Read(p)
}

func (fr *FileReader) ReadAt(p []byte, off int64) (int, error) {
	return fr.File.ReadAt(p, off)
}

func (fr *FileReader) Seek(offset int64, whence int) (int64, error) {
	return fr.File.Seek(offset, whence)
}

func (fr *FileReader) CopyTo(w io.Writer, n int64) (int64, error) {
	return io.CopyN(w, fr.File, n)
}

func (fr *FileReader) Close() error {
	if fr.closed {
		return nil
	}
	fr.closed = true
	return fr.File.Close()
}

func (fm *fileManager) ReadFile(fileName string) (*FileReader, error) {
	file, err := fm.GetFile(fileName)
	if err != nil {
		return nil, err
	}
	return &FileReader{File: file}, nil
}

type FileWriter struct {
	File   *os.File
	Writer *bufio.Writer

	tmpPath string
	path    string
	closed  bool
}

func (fw *FileWriter) Write(p []byte) (n int, err error) {
	return fw.Writer.Write(p)
}

// Close moves the finished file from the tmp folder to its real place
func (fw *FileWriter) Close() error {
	if fw.closed {
		return nil
	}
	fw.closed = true

	err := errors.Join(fw.Writer.Flush(), fw.File.Sync(), fw.File.Close())
	if err == nil {
		err = os.Rename(fw.tmpPath, fw.path)
	}

	if err != nil {
		_ = os.Remove(fw.tmpPath)
		return err
	}

	// Saves the move itself, or a power cut can undo it. Windows can't do this, so errors are ignored
	if dir, err := os.Open(filepath.Dir(fw.path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}

	return nil
}

func (fw *FileWriter) Abort() error {
	if fw.closed {
		return nil
	}
	fw.closed = true
	_ = fw.File.Close()
	return os.Remove(fw.tmpPath)
}

func (fm *fileManager) WriteFile(fileName string) (*FileWriter, error) {
	path, err := fm.joinPath(fileName)
	if err != nil {
		return nil, err
	}

	tmpPath, err := fm.joinPath(filepath.Join(tmpDir, fileName))
	if err != nil {
		return nil, err
	}

	file, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if err != nil {
		return nil, err
	}

	writer := bufio.NewWriterSize(file, writeBufferSize)
	return &FileWriter{File: file, Writer: writer, tmpPath: tmpPath, path: path}, nil
}
