package storage

import "fmt"

func VideoPrefix(videoID int64) string {
	return fmt.Sprintf("videos/%d/", videoID)
}

func VideoSourceKey(videoID int64) string {
	return fmt.Sprintf("videos/%d/source", videoID)
}

func FramesPrefix(videoID int64) string {
	return fmt.Sprintf("videos/%d/frames/", videoID)
}

func FrameKey(videoID int64, idx int32) string {
	return fmt.Sprintf("videos/%d/frames/%06d.jpg", videoID, idx)
}

// RightFramesPrefix holds the right eye of a stereo video, whose frames are
// its left eye. RightFrameKey shares FrameKey's indexes.
func RightFramesPrefix(videoID int64) string {
	return fmt.Sprintf("videos/%d/right/", videoID)
}

func RightFrameKey(videoID int64, idx int32) string {
	return fmt.Sprintf("videos/%d/right/%06d.jpg", videoID, idx)
}

// ZEDKey holds what a ZED camera recorded beside an SVO2 video's frames: its
// IMU samples and per-frame image metadata.
func ZEDKey(videoID int64) string {
	return fmt.Sprintf("videos/%d/zed.json", videoID)
}

// CameraKey holds how an SVO2 video's frames were corrected: both eyes'
// intrinsics, the rectification, and what maps them back to raw pixels, as
// camera.Calibration.
func CameraKey(videoID int64) string {
	return fmt.Sprintf("videos/%d/camera.json", videoID)
}

// DepthPrefix holds a stereo video's depth per frame, at DepthKey: a 16-bit
// grayscale PNG of depth along the left eye's axis in millimetres, 0 where
// invalid, at a fraction of the frame's size that DepthInfoKey records.
func DepthPrefix(videoID int64) string {
	return fmt.Sprintf("videos/%d/depth/", videoID)
}

func DepthKey(videoID int64, idx int32) string {
	return fmt.Sprintf("videos/%d/depth/%06d.png", videoID, idx)
}

// DepthMaskPrefix holds, at DepthMaskKey, an 8-bit grayscale PNG the size of
// the frame's depth: 0 where depth is valid, otherwise bits saying why not.
func DepthMaskPrefix(videoID int64) string {
	return fmt.Sprintf("videos/%d/depth-mask/", videoID)
}

func DepthMaskKey(videoID int64, idx int32) string {
	return fmt.Sprintf("videos/%d/depth-mask/%06d.png", videoID, idx)
}

// DepthInfoKey describes a video's stored depth as depth.Info: its size and
// scale, the geometry and settings it came from, and the camera profile
// version.
func DepthInfoKey(videoID int64) string {
	return fmt.Sprintf("videos/%d/depth.json", videoID)
}

func EmbeddingsPrefix(videoID int64) string {
	return fmt.Sprintf("videos/%d/embeddings/", videoID)
}

// EmbeddingKey holds the SAM image embedding of a frame. The clip records
// which model computed it.
func EmbeddingKey(videoID int64, idx int32) string {
	return fmt.Sprintf("videos/%d/embeddings/%06d.pt", videoID, idx)
}

func DatasetPrefix(id int64) string {
	return fmt.Sprintf("datasets/%d/", id)
}

func DatasetKey(id int64) string {
	return fmt.Sprintf("datasets/%d/dataset.zip", id)
}

func LabelExamplesPrefix(labelTypeID int64) string {
	return fmt.Sprintf("label-types/%d/examples/", labelTypeID)
}

const BackupsPrefix = "backups/"

func BackupKey(name string) string {
	return BackupsPrefix + name
}

func TrainingRunPrefix(runID int64) string {
	return fmt.Sprintf("training-runs/%d/", runID)
}

// TrainingDatasetKey is the dataset a run trained on, in the export layout.
func TrainingDatasetKey(runID int64) string {
	return fmt.Sprintf("training-runs/%d/dataset.zip", runID)
}

// TrainingWeightsKey holds the best epoch's Ultralytics weights.
func TrainingWeightsKey(runID int64) string {
	return fmt.Sprintf("training-runs/%d/best.pt", runID)
}

// ModelUploadsPrefix holds weights the browser uploaded, until AddModel
// copies them to a run.
const ModelUploadsPrefix = "model-uploads/"

// PrelabelerPreviewKey is the mask from a pre-labeler's latest preview. Each
// preview replaces it.
func PrelabelerPreviewKey(name string) string {
	return fmt.Sprintf("prelabelers/%s/preview.png", name)
}

// DistractorsPrefix holds the distractor library's images.
const DistractorsPrefix = "distractors/"

func DistractorPrefix(id int64) string {
	return fmt.Sprintf("%s%d/", DistractorsPrefix, id)
}

// DistractorUploadKey is the image as the browser uploaded it, kept until
// processing succeeds so a failed one can be retried.
func DistractorUploadKey(id int64) string {
	return DistractorPrefix(id) + "upload"
}

func DistractorKey(id int64) string {
	return DistractorPrefix(id) + "image.jpg"
}

func DistractorThumbnailKey(id int64) string {
	return DistractorPrefix(id) + "thumb.jpg"
}
