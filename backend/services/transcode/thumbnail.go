package transcode

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ExtractThumbnailFrame captures a real JPEG frame from a video file using FFmpeg.
// It tries 1 second in to skip black lead-in frames, then falls back to the very first frame (0s).
func ExtractThumbnailFrame(ctx context.Context, videoPath, outputPath string) error {
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return fmt.Errorf("create thumbnail dir: %w", err)
	}

	ffmpegBin := GetFFmpegPath()
	timestamps := []string{"00:00:01", "00:00:00"}
	var lastErr error
	var lastStderr string

	for _, ts := range timestamps {
		execCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		args := []string{
			"-y",
			"-ss", ts,
			"-i", videoPath,
			"-frames:v", "1",
			"-q:v", "2",
			"-vf", "scale='min(1280,iw)':-2",
			outputPath,
		}
		cmd := exec.CommandContext(execCtx, ffmpegBin, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		cancel()

		if err == nil {
			if info, statErr := os.Stat(outputPath); statErr == nil && info.Size() > 0 {
				return nil
			}
		}
		lastErr = err
		lastStderr = stderr.String()
		if len(lastStderr) > 400 {
			lastStderr = lastStderr[len(lastStderr)-400:]
		}
	}

	if lastErr != nil {
		return fmt.Errorf("extract thumbnail via ffmpeg failed: %w | %s", lastErr, lastStderr)
	}
	return fmt.Errorf("extract thumbnail produced empty file")
}

