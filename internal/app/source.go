package app

import (
	"errors"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
)

type sourceWarning struct {
	id, message string
}

func (w *sourceWarning) Error() string { return w.message }

// A missing signature belongs to an older record. Never fingerprint the
// current occupant of its path and assume it was the original upload.
func submissionConflict(j, other lecture.Job, samePath bool) error {
	if j.Size != other.Size && other.Size != 0 {
		return nil
	}
	reason := "旧记录没有内容校验信息，无法确认是否为同一文件。"
	if j.SourceDigest != "" && other.SourceDigest != "" {
		if j.SourceDigest != other.SourceDigest {
			return nil
		}
		if j.Size <= media.WholeSourceLimit {
			return errors.New("文件内容与「" + other.Name + "」相同，上次提交可能已计费。请到「文稿库 → 需关注」核查。")
		}
		reason = "文件大小和首、中、尾片段相同，未比对完整文件。"
	} else if !samePath && j.Name != other.Name {
		return nil
	}
	return &sourceWarning{other.ID, "「" + other.Name + "」可能已计费。" + reason}
}
