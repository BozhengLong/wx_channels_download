package wxchannels

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"wx_channel/internal/pipeline"
	scraper "wx_channel/pkg/scraper/wxchannels"
)

// DecryptNode decrypts the downloaded file using the decode key.
// Context values:
//   - "input_file": path to the downloaded file
//   - "decode_key": decrypt key as uint64
//
// Output:
//   - "decrypted_file": path to the decrypted file
var DecryptNode = pipeline.NewFuncNode("decrypt", "decrypt", func(ctx context.Context, pc *pipeline.Context) error {
	inputFile, _ := pc.Values["input_file"].(string)
	if inputFile == "" {
		return fmt.Errorf("缺少 input_file")
	}

	decodeKeyStr, _ := pc.Values["decode_key"].(string)
	if decodeKeyStr == "" {
		if key, ok := pc.Values["decode_key"].(uint64); ok {
			decodeKeyStr = strconv.FormatUint(key, 10)
		}
	}
	key, err := strconv.ParseUint(decodeKeyStr, 10, 64)
	if err != nil {
		return fmt.Errorf("解析 decode_key 失败: %w", err)
	}

	tmpFile := inputFile + ".tmp"
	if err := scraper.DecryptFile(inputFile, tmpFile, key, 131072); err != nil {
		_ = os.Remove(tmpFile)
		return err
	}
	if err := os.Rename(tmpFile, inputFile); err != nil {
		_ = os.Remove(tmpFile)
		return fmt.Errorf("原地替换解密文件失败: %w", err)
	}

	pc.Values["decrypted_file"] = inputFile
	return nil
})

// ConvertMP3Node converts the decrypted file to MP3 using ffmpeg.
// Context values:
//   - "decrypted_file": path to the decrypted file
//
// Output:
//   - "mp3_file": path to the MP3 file
var ConvertMP3Node = pipeline.NewFuncNode("convert_mp3", "convert_mp3", func(ctx context.Context, pc *pipeline.Context) error {
	decryptedFile, _ := pc.Values["decrypted_file"].(string)
	if decryptedFile == "" {
		return fmt.Errorf("缺少 decrypted_file")
	}

	baseName := filepath.Base(decryptedFile)
	ext := filepath.Ext(baseName)
	mp3File := filepath.Join(filepath.Dir(decryptedFile), strings.TrimSuffix(baseName, ext)+".mp3")

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-i", decryptedFile,
		"-vn",
		"-acodec", "libmp3lame",
		"-ab", "192k",
		"-f", "mp3",
		"-y",
		mp3File,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg 转换失败: %w\n%s", err, string(output))
	}

	pc.Values["mp3_file"] = mp3File
	return nil
})

// StreamConvertNode converts a stream file to a playable format.
// MKV and MP4 files pass through unchanged. FLV/TS files are remuxed to MP4.
//
// Context values:
//   - "input_file": original downloaded file path
//
// Output:
//   - "mp4_file": final playable file path (may be the original MKV or converted MP4)
var StreamConvertNode = pipeline.NewFuncNode("stream_convert", "stream_convert", func(ctx context.Context, pc *pipeline.Context) error {
	inputFile, _ := pc.Values["input_file"].(string)
	if inputFile == "" {
		return fmt.Errorf("缺少 input_file")
	}

	ext := strings.ToLower(filepath.Ext(inputFile))
	// MKV and MP4 can play directly, skip conversion
	if ext == ".mp4" || ext == ".mkv" {
		pc.Values["mp4_file"] = inputFile
		return nil
	}

	baseName := filepath.Base(inputFile)
	mp4File := filepath.Join(filepath.Dir(inputFile), strings.TrimSuffix(baseName, ext)+".mp4")

	// ffmpeg remux, not re-encode
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-i", inputFile,
		"-c", "copy",
		"-bsf:a", "aac_adtstoasc",
		"-movflags", "+faststart",
		"-y",
		mp4File,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(mp4File)
		return fmt.Errorf("ffmpeg stream remux 失败: %w\n%s", err, string(output))
	}

	// Delete the original file, replace with MP4
	if mp4File != inputFile {
		_ = os.Remove(inputFile)
	}

	pc.Values["mp4_file"] = mp4File
	return nil
})
