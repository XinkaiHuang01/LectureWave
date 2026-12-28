package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

const sampleBlock = 64 << 10
const wholeSource = 3 * sampleBlock

// This local-only digest is an exact content check for small inputs. For
// larger files it can only suggest a match and never disallows an override.
func sourceDigest(r io.ReaderAt, size int64) (string, error) {
	h := sha256.New()
	if size <= wholeSource {
		if _, err := io.CopyN(h, io.NewSectionReader(r, 0, size), size); err != nil {
			return "", err
		}
	} else {
		buf := make([]byte, sampleBlock)
		for _, offset := range []int64{0, (size - sampleBlock) / 2, size - sampleBlock} {
			if _, err := r.ReadAt(buf, offset); err != nil {
				return "", err
			}
			h.Write(buf)
		}
	}
	return "v1-" + hex.EncodeToString(h.Sum(nil)), nil
}

func readSource(path string, size int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("无法读取本地媒体，请检查文件权限。")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size || size <= 0 || size > maxSize {
		return "", errors.New("文件大小已变化，请重新选择。")
	}
	digest, err := sourceDigest(f, size)
	after, statErr := f.Stat()
	if err != nil || statErr != nil || after.Size() != size || !after.ModTime().Equal(info.ModTime()) {
		return "", errors.New("文件读取中断或内容正在变化，请稍后重新选择。")
	}
	return digest, nil
}

type sourceWarning struct {
	id, message string
}

func (w *sourceWarning) Error() string { return w.message }

// A missing signature belongs to an older record. Never fingerprint the
// current occupant of its path and assume it was the original upload.
func submissionConflict(j, other Job, samePath bool) error {
	if j.Size != other.Size && other.Size != 0 {
		return nil
	}
	reason := "旧记录没有内容校验信息，无法确认是否为同一文件。"
	if j.SourceDigest != "" && other.SourceDigest != "" {
		if j.SourceDigest != other.SourceDigest {
			return nil
		}
		if j.Size <= wholeSource {
			return errors.New("文件内容与「" + other.Name + "」相同，上次提交可能已计费。请到「转写记录 → 待处理」核查。")
		}
		reason = "文件大小和首、中、尾片段相同，未比对完整文件。"
	} else if !samePath && j.Name != other.Name {
		return nil
	}
	return &sourceWarning{other.ID, "「" + other.Name + "」可能已计费。" + reason}
}
