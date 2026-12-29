package media

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

const sampleBlock = 64 << 10
const WholeSourceLimit = 3 * sampleBlock

// This local-only digest is an exact content check for small inputs. For
// larger files it can only suggest a match and never disallows an override.
func SourceDigest(r io.ReaderAt, size int64) (string, error) {
	h := sha256.New()
	if size <= WholeSourceLimit {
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

func ReadSource(path string, size int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("无法读取本地媒体，请检查文件权限。")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size || size <= 0 || size > maxSize {
		return "", errors.New("文件大小已变化，请重新选择。")
	}
	digest, err := SourceDigest(f, size)
	after, statErr := f.Stat()
	if err != nil || statErr != nil || after.Size() != size || !after.ModTime().Equal(info.ModTime()) {
		return "", errors.New("文件读取中断或内容正在变化，请稍后重新选择。")
	}
	return digest, nil
}
