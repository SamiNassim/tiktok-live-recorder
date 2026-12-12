package recording

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

var errDuplicateVideoTime = errors.New("duplicate FLV video decode time")

// scanFLV checks tag framing and decode times without decoding media
// or writing temporary files. Stop at the first reason to skip stream copy.
// The converter still checks the full input and verifies the resulting MP4.
func scanFLV(ctx context.Context, source string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	in := bufio.NewReaderSize(f, 512<<10)
	header, err := in.Peek(9)
	if err == io.EOF {
		return nil // Leave unrecognized input to the normal FFmpeg diagnostics.
	}
	if err != nil {
		return err
	}
	offset := int(binary.BigEndian.Uint32(header[5:]))
	if string(header[:3]) != "FLV" || header[3] != 1 || offset < 9 || offset > 64<<10 {
		return nil
	}
	if _, err := in.Discard(offset + 4); err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}

	pos := int64(offset + 4)
	var clock flvMediaClock
	var codec string
	var haveVideo bool
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := in.Peek(11)
		if err == io.EOF {
			if len(h) == 0 {
				return nil
			}
			return &flvTruncatedTail{pos}
		}
		if err != nil {
			return err
		}
		kind, stamp := h[0], flvTimestamp(h)
		size := int(h[1])<<16 | int(h[2])<<8 | int(h[3])
		// Five payload bytes cover both classic and enhanced FLV codec IDs.
		tag, err := in.Peek(11 + min(size, 5))
		if err == io.EOF {
			return &flvTruncatedTail{pos}
		}
		if err != nil {
			return err
		}
		payload := tag[11:]
		if kind == 9 {
			current, packet, _, _ := videoPacket(payload)
			if current != "" && (packet == 0 || packet == 1 || packet == 3) {
				if codec != "" && current != codec {
					return fmt.Errorf("FLV video tag at byte %d: %w", pos, &videoCodecChange{codec, current})
				}
				codec = current
			}
		}
		if isFLVMedia(kind, payload) {
			// Compare decode times per track. Presentation times can be out
			// of order in a healthy stream containing B-frames.
			if kind == 9 {
				if haveVideo && stamp == clock.video {
					return fmt.Errorf("FLV tag at byte %d: %w", pos, errDuplicateVideoTime)
				}
				haveVideo = true
			}
			if err := clock.advance(kind, stamp); err != nil {
				return fmt.Errorf("FLV tag at byte %d: %w", pos, err)
			}
		}
		tagSize := 11 + size + 4
		if _, err := in.Discard(tagSize); err != nil {
			if err == io.EOF {
				return &flvTruncatedTail{pos} // Partial payload or missing PreviousTagSize.
			}
			return err
		}
		pos += int64(tagSize)
	}
}

func needsFLVRecovery(err error) bool {
	var codecChange *videoCodecChange
	var rewind *flvTimestampRewind
	var truncated *flvTruncatedTail
	return errors.As(err, &codecChange) || errors.As(err, &rewind) ||
		errors.As(err, &truncated) || errors.Is(err, errDuplicateVideoTime)
}
