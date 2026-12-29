// Package media inspects local recordings and prepares audio for transcription.
package media

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var Extensions = strings.Fields(".mp4 .mov .m4v .mkv .webm .avi .flv .ts .mts .m2ts .mpg .mpeg .wmv .mp3 .wav .m4a .aac .flac .ogg .opus .wma")

const Demuxers = "mov,matroska,webm,avi,mpegts,mp3,wav,aac,ogg,flac,asf,flv,mpeg"
const maxSize = 5 << 30

type LocalFile struct {
	Path, Name, Relative string
	Size, Modified       int64
}

func InspectPath(path, relative string) (LocalFile, error) {
	var file LocalFile
	if !filepath.IsAbs(path) || !slices.Contains(Extensions, strings.ToLower(filepath.Ext(path))) {
		return file, errors.New("请选择支持的本地视频或音频。")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSize {
		return file, errors.New("文件为空、不可访问或超过 5 GiB。")
	}
	return LocalFile{path, filepath.Base(path), relative, info.Size(), info.ModTime().UnixMilli()}, nil
}

func Files(paths []string) ([]LocalFile, error) {
	list := []LocalFile{}
	for _, path := range paths {
		info, e := os.Stat(path)
		if e != nil {
			continue
		}
		if !info.IsDir() {
			if f, e := InspectPath(path, ""); e == nil {
				list = append(list, f)
			}
			continue
		}
		if e := filepath.WalkDir(path, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				if p == path {
					return e
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() && p != path && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(filepath.Dir(path), p)
				if f, e := InspectPath(p, filepath.ToSlash(rel)); e == nil {
					list = append(list, f)
				}
			}
			return nil
		}); e != nil {
			return nil, e
		}
	}
	if len(paths) > 0 && len(list) == 0 {
		return nil, errors.New("没有找到可转写且未超过 5 GiB 的音视频文件。")
	}
	return list, nil
}
