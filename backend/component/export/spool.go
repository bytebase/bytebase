package export

import (
	stderrors "errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/klauspost/compress/zstd"
	"github.com/pkg/errors"
)

const (
	// DefaultSpoolFrameSize is the uncompressed byte size of each spool frame,
	// aligned with SharePoint's 20 MiB upload chunk size.
	DefaultSpoolFrameSize = 64 * 320 * 1024
	// DefaultSpoolMemoryBytes is the maximum stored frame bytes kept in RAM
	// before spilling to disk.
	DefaultSpoolMemoryBytes = 16 * 1024 * 1024
	// MaxSharePointExportBytes caps the logical uncompressed size of an export.
	MaxSharePointExportBytes = 10 * 1024 * 1024 * 1024
	// DefaultSpoolDiskBudgetBytes is the shared disk budget across concurrent spools.
	DefaultSpoolDiskBudgetBytes = 4 * 1024 * 1024 * 1024
	// DefaultSpoolFreeDiskReserveBytes is the minimum free space left on disk
	// after any spool spill write.
	DefaultSpoolFreeDiskReserveBytes = 512 * 1024 * 1024

	spoolFilePrefix = "export-"
)

// ErrExportLimitExceeded is returned when an export exceeds its logical byte
// cap or the server's temporary disk budget or free-space reserve.
var ErrExportLimitExceeded = errors.New("export exceeds maximum allowed size")

// DefaultDiskBudget is the process-wide temporary disk budget shared by spools
// that do not supply a custom DiskBudget.
var DefaultDiskBudget = NewDiskBudget(DefaultSpoolDiskBudgetBytes)

var (
	zstdEncoderPool = sync.Pool{
		New: func() any {
			enc, err := zstd.NewWriter(nil,
				zstd.WithEncoderLevel(zstd.SpeedFastest),
				zstd.WithEncoderConcurrency(1),
			)
			if err != nil {
				panic(err)
			}
			return enc
		},
	}
	zstdDecoderPool = sync.Pool{
		New: func() any {
			dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
			if err != nil {
				panic(err)
			}
			return dec
		},
	}
)

type byteBudget struct {
	limit int64
	used  atomic.Int64
}

func (b *byteBudget) reserve(n int64) bool {
	if n <= 0 {
		return true
	}
	for {
		cur := b.used.Load()
		if n > b.limit-cur {
			return false
		}
		if b.used.CompareAndSwap(cur, cur+n) {
			return true
		}
	}
}

func (b *byteBudget) release(n int64) {
	if n <= 0 {
		return
	}
	b.used.Add(-n)
}

// DiskBudget tracks and bounds temporary disk bytes across concurrent spools.
type DiskBudget struct {
	b byteBudget
}

// NewDiskBudget creates a DiskBudget capped at limitBytes.
func NewDiskBudget(limitBytes int64) *DiskBudget {
	return &DiskBudget{b: byteBudget{limit: max(limitBytes, 0)}}
}

// Reserve attempts to reserve n bytes from the budget.
func (b *DiskBudget) Reserve(n int64) bool {
	return b.b.reserve(n)
}

// Release returns n previously reserved bytes to the budget.
func (b *DiskBudget) Release(n int64) {
	b.b.release(n)
}

// Used returns the currently reserved byte count.
func (b *DiskBudget) Used() int64 {
	return b.b.used.Load()
}

// Limit returns the maximum byte budget.
func (b *DiskBudget) Limit() int64 {
	return b.b.limit
}

// MemoryBudget tracks and bounds stored-frame RAM bytes across spools sharing
// one export allowance.
type MemoryBudget struct {
	b byteBudget
}

// NewMemoryBudget creates a MemoryBudget capped at limitBytes.
func NewMemoryBudget(limitBytes int64) *MemoryBudget {
	return &MemoryBudget{b: byteBudget{limit: max(limitBytes, 0)}}
}

// Reserve attempts to reserve n bytes from the budget.
func (b *MemoryBudget) Reserve(n int64) bool {
	return b.b.reserve(n)
}

// Release returns n previously reserved bytes to the budget.
func (b *MemoryBudget) Release(n int64) {
	b.b.release(n)
}

// Used returns the currently reserved byte count.
func (b *MemoryBudget) Used() int64 {
	return b.b.used.Load()
}

// Limit returns the maximum byte budget.
func (b *MemoryBudget) Limit() int64 {
	return b.b.limit
}

// CleanupOrphanedSpools removes any leftover export-* regular files in tempDir.
// It returns nil if tempDir does not exist.
func CleanupOrphanedSpools(tempDir string) error {
	if tempDir == "" {
		return nil
	}
	entries, err := os.ReadDir(tempDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), spoolFilePrefix) {
			continue
		}
		if err := os.Remove(filepath.Join(tempDir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return stderrors.Join(errs...)
}

// SpoolOptions configures a FramedSpool. Zero values use package defaults;
// zstd compression is enabled unless DisableCompression is set.
type SpoolOptions struct {
	// TempDir holds spilled export-* files and is created on first disk spill.
	// Defaults to os.TempDir() when empty.
	TempDir string
	// DisableCompression stores frames uncompressed. Set this for pre-compressed
	// formats such as XLSX or when WriteAt patching is required.
	DisableCompression bool
	// FrameSize is the uncompressed byte size of each full frame.
	// Defaults to DefaultSpoolFrameSize (20 MiB).
	FrameSize int
	// MaxMemoryBytes is the per-spool stored-frame RAM limit before spilling to
	// disk. Zero uses MemoryBudget.Limit() (or DefaultSpoolMemoryBytes when
	// MemoryBudget is nil); negative disables the RAM tier.
	MaxMemoryBytes int64
	// MemoryBudget bounds stored-frame RAM bytes across spools sharing it.
	// Nil creates a private budget sized from MaxMemoryBytes.
	MemoryBudget *MemoryBudget
	// MaxLogicalBytes caps total logical uncompressed bytes written.
	// Zero uses MaxSharePointExportBytes (10 GiB).
	MaxLogicalBytes int64
	// DiskBudget bounds total spilled bytes across concurrent spools.
	// Nil uses DefaultDiskBudget (4 GiB).
	DiskBudget *DiskBudget
	// FreeDiskReserveBytes is the minimum free space that must remain on
	// TempDir's filesystem after a spill write. Zero uses
	// DefaultSpoolFreeDiskReserveBytes (512 MiB); negative disables the check.
	FreeDiskReserveBytes int64
	// StatfsFreeBytes returns available bytes on dir's filesystem.
	// Nil uses OS statfs.
	StatfsFreeBytes func(dir string) (int64, error)
}

type spoolFrame struct {
	diskOffset int64
	storedLen  int
	rawLen     int
	compressed bool
}

// FramedSpool buffers an export stream in independent fixed-size frames, keeping
// small exports in RAM and spilling larger ones to a temporary file under
// DiskBudget and free-space guardrails. After Finish, ReadAt is safe for
// concurrent use.
type FramedSpool struct {
	tempDir              string
	compress             bool
	frameSize            int
	maxMemoryBytes       int64
	memoryBudget         *MemoryBudget
	maxLogicalBytes      int64
	diskBudget           *DiskBudget
	freeDiskReserveBytes int64
	statfsFreeBytes      func(dir string) (int64, error)
	writeFileAt          func(f *os.File, p []byte, off int64) (int, error)

	rawBuf       []byte
	logicalSize  int64
	storedBytes  int64
	frames       []spoolFrame
	memFrames    [][]byte
	memReserved  int64
	file         *os.File
	filePath     string
	fileSize     int64
	diskReserved int64
	finished     bool
	closed       bool
}

var (
	_ io.Writer   = (*FramedSpool)(nil)
	_ io.WriterAt = (*FramedSpool)(nil)
	_ io.ReaderAt = (*FramedSpool)(nil)
	_ io.Closer   = (*FramedSpool)(nil)
)

// NewFramedSpool creates a FramedSpool with opts.
func NewFramedSpool(opts SpoolOptions) *FramedSpool {
	tempDir := opts.TempDir
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	frameSize := opts.FrameSize
	if frameSize <= 0 {
		frameSize = DefaultSpoolFrameSize
	}
	memBudget := opts.MemoryBudget
	maxMem := opts.MaxMemoryBytes
	if memBudget == nil {
		if maxMem == 0 {
			maxMem = DefaultSpoolMemoryBytes
		} else if maxMem < 0 {
			maxMem = 0
		}
		memBudget = NewMemoryBudget(maxMem)
	} else {
		if maxMem == 0 {
			maxMem = memBudget.Limit()
		} else if maxMem < 0 {
			maxMem = 0
		}
	}
	maxLogical := opts.MaxLogicalBytes
	if maxLogical <= 0 {
		maxLogical = MaxSharePointExportBytes
	}
	budget := opts.DiskBudget
	if budget == nil {
		budget = DefaultDiskBudget
	}
	freeReserve := opts.FreeDiskReserveBytes
	if freeReserve == 0 {
		freeReserve = DefaultSpoolFreeDiskReserveBytes
	} else if freeReserve < 0 {
		freeReserve = 0
	}
	statfsFn := opts.StatfsFreeBytes
	if statfsFn == nil {
		statfsFn = defaultStatfsFreeBytes
	}

	return &FramedSpool{
		tempDir:              tempDir,
		compress:             !opts.DisableCompression,
		frameSize:            frameSize,
		maxMemoryBytes:       maxMem,
		memoryBudget:         memBudget,
		maxLogicalBytes:      maxLogical,
		diskBudget:           budget,
		freeDiskReserveBytes: freeReserve,
		statfsFreeBytes:      statfsFn,
	}
}

// Write appends p to the spool, flushing a frame whenever rawBuf reaches FrameSize.
func (s *FramedSpool) Write(p []byte) (int, error) {
	if s.closed || s.finished {
		return 0, errors.New("spool is not writable")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if int64(len(p)) > s.maxLogicalBytes-s.logicalSize {
		return 0, errors.Wrapf(ErrExportLimitExceeded, "exceeds %d-byte logical limit", s.maxLogicalBytes)
	}

	written := 0
	for len(p) > 0 {
		space := s.frameSize - len(s.rawBuf)
		take := min(len(p), space)
		s.growRawBuf(len(s.rawBuf) + take)
		s.rawBuf = append(s.rawBuf, p[:take]...)
		s.logicalSize += int64(take)
		written += take
		p = p[take:]

		if len(s.rawBuf) == s.frameSize {
			if err := s.flushFrame(); err != nil {
				return written, err
			}
		}
	}
	return written, nil
}

func (s *FramedSpool) growRawBuf(needed int) {
	if cap(s.rawBuf) >= needed {
		return
	}
	newCap := max(cap(s.rawBuf)*2, 4096)
	for newCap < needed {
		newCap *= 2
	}
	if newCap > s.frameSize {
		newCap = s.frameSize
	}
	next := make([]byte, len(s.rawBuf), newCap)
	copy(next, s.rawBuf)
	s.rawBuf = next
}

func (s *FramedSpool) flushFrame() error {
	rawLen := len(s.rawBuf)
	if rawLen == 0 {
		return nil
	}

	var (
		frameBytes []byte
		compressed bool
		ownsBytes  bool
	)
	if s.compress {
		enc := getZstdEncoder()
		encoded := enc.EncodeAll(s.rawBuf, nil)
		zstdEncoderPool.Put(enc)
		if len(encoded) < rawLen {
			frameBytes = encoded
			compressed = true
			ownsBytes = true
		} else {
			frameBytes = s.rawBuf
		}
	} else {
		frameBytes = s.rawBuf
	}

	if s.file == nil {
		frameLen := int64(len(frameBytes))
		if s.storedBytes+frameLen <= s.maxMemoryBytes && s.memoryBudget.Reserve(frameLen) {
			stored := frameBytes
			if !ownsBytes {
				stored = make([]byte, len(frameBytes))
				copy(stored, frameBytes)
			}
			s.memFrames = append(s.memFrames, stored)
			s.frames = append(s.frames, spoolFrame{
				storedLen:  len(stored),
				rawLen:     rawLen,
				compressed: compressed,
			})
			s.storedBytes += frameLen
			s.memReserved += frameLen
			s.rawBuf = s.rawBuf[:0]
			return nil
		}
		if err := s.spillToDisk(frameBytes, rawLen, compressed); err != nil {
			return err
		}
		s.rawBuf = s.rawBuf[:0]
		return nil
	}

	delta := int64(len(frameBytes))
	if err := s.reserveDiskSpace(delta); err != nil {
		return err
	}
	if _, err := s.file.WriteAt(frameBytes, s.fileSize); err != nil {
		s.diskBudget.Release(delta)
		s.diskReserved -= delta
		return errors.Wrap(err, "failed to write spool frame to disk")
	}
	s.frames = append(s.frames, spoolFrame{
		diskOffset: s.fileSize,
		storedLen:  len(frameBytes),
		rawLen:     rawLen,
		compressed: compressed,
	})
	s.fileSize += delta
	s.storedBytes += delta
	s.rawBuf = s.rawBuf[:0]
	return nil
}

func (s *FramedSpool) fileWriteAt(f *os.File, p []byte, off int64) (int, error) {
	if s.writeFileAt != nil {
		return s.writeFileAt(f, p, off)
	}
	return f.WriteAt(p, off)
}

func (s *FramedSpool) spillToDisk(newFrame []byte, newRawLen int, newCompressed bool) error {
	totalToSpill := s.storedBytes + int64(len(newFrame))
	if err := s.reserveDiskSpace(totalToSpill); err != nil {
		return err
	}

	f, err := os.CreateTemp(s.tempDir, spoolFilePrefix+"*")
	if err != nil {
		s.diskBudget.Release(totalToSpill)
		s.diskReserved -= totalToSpill
		return errors.Wrap(err, "failed to create spool file")
	}

	rollback := func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
		s.diskBudget.Release(totalToSpill)
		s.diskReserved -= totalToSpill
	}

	offsets := make([]int64, len(s.memFrames))
	var offset int64
	for i, mf := range s.memFrames {
		if _, err := s.fileWriteAt(f, mf, offset); err != nil {
			rollback()
			return errors.Wrap(err, "failed to spill spool frame to disk")
		}
		offsets[i] = offset
		offset += int64(len(mf))
	}
	if _, err := s.fileWriteAt(f, newFrame, offset); err != nil {
		rollback()
		return errors.Wrap(err, "failed to write spool frame to disk")
	}

	s.file = f
	s.filePath = f.Name()
	for i, off := range offsets {
		s.frames[i].diskOffset = off
	}
	s.frames = append(s.frames, spoolFrame{
		diskOffset: offset,
		storedLen:  len(newFrame),
		rawLen:     newRawLen,
		compressed: newCompressed,
	})
	offset += int64(len(newFrame))
	s.fileSize = offset
	s.storedBytes = offset
	s.memFrames = nil
	if s.memReserved > 0 {
		s.memoryBudget.Release(s.memReserved)
		s.memReserved = 0
	}
	return nil
}

func (s *FramedSpool) reserveDiskSpace(delta int64) error {
	if !s.diskBudget.Reserve(delta) {
		return errors.Wrap(ErrExportLimitExceeded, "temporary disk budget exhausted")
	}
	if s.file == nil {
		if err := os.MkdirAll(s.tempDir, 0o700); err != nil {
			s.diskBudget.Release(delta)
			return errors.Wrap(err, "failed to create spool temp directory")
		}
	}
	if s.freeDiskReserveBytes > 0 {
		freeBytes, err := s.statfsFreeBytes(s.tempDir)
		if err != nil {
			s.diskBudget.Release(delta)
			return errors.Wrap(err, "failed to check free disk space")
		}
		if freeBytes < delta || freeBytes-delta < s.freeDiskReserveBytes {
			s.diskBudget.Release(delta)
			return errors.Wrap(ErrExportLimitExceeded, "insufficient free space in temporary directory")
		}
	}
	s.diskReserved += delta
	return nil
}

// WriteAt overwrites previously written bytes in an uncompressed spool before
// Finish is called (used to patch ZIP64 local file headers).
func (s *FramedSpool) WriteAt(p []byte, off int64) (int, error) {
	if s.compress {
		return 0, errors.New("WriteAt is not supported on a compressed spool")
	}
	if s.closed || s.finished {
		return 0, errors.New("spool is not writable")
	}
	if off < 0 || int64(len(p)) > s.logicalSize-off {
		return 0, errors.Errorf("WriteAt range [%d:%d] out of bounds (size %d)", off, off+int64(len(p)), s.logicalSize)
	}
	if len(p) == 0 {
		return 0, nil
	}

	flushedBytes := int64(len(s.frames)) * int64(s.frameSize)
	written := 0
	curOff := off
	rem := p
	for len(rem) > 0 {
		if curOff >= flushedBytes {
			tailOff := int(curOff - flushedBytes)
			n := copy(s.rawBuf[tailOff:], rem)
			written += n
			curOff += int64(n)
			rem = rem[n:]
			continue
		}
		frameIdx := int(curOff / int64(s.frameSize))
		intraOff := int(curOff % int64(s.frameSize))
		chunk := min(len(rem), s.frames[frameIdx].rawLen-intraOff)
		if s.file != nil {
			if _, err := s.file.WriteAt(rem[:chunk], s.frames[frameIdx].diskOffset+int64(intraOff)); err != nil {
				return written, err
			}
		} else {
			copy(s.memFrames[frameIdx][intraOff:intraOff+chunk], rem[:chunk])
		}
		written += chunk
		curOff += int64(chunk)
		rem = rem[chunk:]
	}
	return written, nil
}

// Finish flushes any buffered tail frame, releases the write buffer, and seals
// the spool for concurrent ReadAt calls.
func (s *FramedSpool) Finish() error {
	if s.closed {
		return errors.New("spool is closed")
	}
	if s.finished {
		return nil
	}
	if err := s.flushFrame(); err != nil {
		return err
	}
	s.rawBuf = nil
	s.finished = true
	return nil
}

// Size returns the exact total logical uncompressed bytes written.
func (s *FramedSpool) Size() int64 {
	return s.logicalSize
}

// InMemory reports whether the spool currently stores its frames in RAM rather
// than a temporary file on disk.
func (s *FramedSpool) InMemory() bool {
	return s.file == nil && !s.closed
}

// ReadAt reads len(p) uncompressed bytes starting at logical offset off.
// It is safe for concurrent use after Finish returns nil.
func (s *FramedSpool) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative offset")
	}
	if s.closed {
		return 0, os.ErrClosed
	}
	if !s.finished {
		return 0, errors.New("spool must be finished before reading")
	}
	if off >= s.logicalSize {
		return 0, io.EOF
	}

	total := 0
	curOff := off
	for total < len(p) && curOff < s.logicalSize {
		frameIdx := int(curOff / int64(s.frameSize))
		intraOff := int(curOff % int64(s.frameSize))
		f := s.frames[frameIdx]
		need := min(len(p)-total, f.rawLen-intraOff)

		if err := s.readFromFrame(frameIdx, f, intraOff, p[total:total+need]); err != nil {
			return total, err
		}
		total += need
		curOff += int64(need)
	}
	if total < len(p) {
		return total, io.EOF
	}
	return total, nil
}

func (s *FramedSpool) readFromFrame(frameIdx int, f spoolFrame, intraOff int, dst []byte) error {
	if !f.compressed {
		if s.file != nil {
			if _, err := s.file.ReadAt(dst, f.diskOffset+int64(intraOff)); err != nil {
				if errors.Is(err, io.EOF) {
					return io.ErrUnexpectedEOF
				}
				return err
			}
			return nil
		}
		copy(dst, s.memFrames[frameIdx][intraOff:intraOff+len(dst)])
		return nil
	}

	var compBytes []byte
	if s.file != nil {
		compBytes = make([]byte, f.storedLen)
		if _, err := s.file.ReadAt(compBytes, f.diskOffset); err != nil {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
	} else {
		compBytes = s.memFrames[frameIdx]
	}

	dec := getZstdDecoder()
	defer zstdDecoderPool.Put(dec)

	// Fast path: aligned full-frame reads decode straight into the caller's slice.
	if intraOff == 0 && len(dst) == f.rawLen {
		decoded, err := dec.DecodeAll(compBytes, dst[:0:f.rawLen])
		if err != nil {
			return err
		}
		if len(decoded) != f.rawLen {
			return errors.Errorf("corrupt spool frame %d: expected %d bytes, got %d", frameIdx, f.rawLen, len(decoded))
		}
		if len(decoded) > 0 && &decoded[0] != &dst[0] {
			copy(dst, decoded)
		}
		return nil
	}

	decoded, err := dec.DecodeAll(compBytes, make([]byte, 0, f.rawLen))
	if err != nil {
		return err
	}
	if len(decoded) != f.rawLen {
		return errors.Errorf("corrupt spool frame %d: expected %d bytes, got %d", frameIdx, f.rawLen, len(decoded))
	}
	copy(dst, decoded[intraOff:intraOff+len(dst)])
	return nil
}

// statfsAvailableBytes converts statfs block counts into available bytes.
// On 64-bit Linux, f_bavail is signed in the kernel ABI and wraps negative
// values into the top half of uint64, which must clamp to 0.
func statfsAvailableBytes(bavail uint64, bsize int64) int64 {
	if bsize <= 0 || bavail == 0 || bavail >= 1<<63 {
		return 0
	}
	avail := int64(bavail)
	if avail > math.MaxInt64/bsize {
		return math.MaxInt64
	}
	return avail * bsize
}

func getZstdEncoder() *zstd.Encoder {
	if enc, ok := zstdEncoderPool.Get().(*zstd.Encoder); ok {
		return enc
	}
	enc, err := zstd.NewWriter(nil,
		zstd.WithEncoderLevel(zstd.SpeedFastest),
		zstd.WithEncoderConcurrency(1),
	)
	if err != nil {
		panic(err)
	}
	return enc
}

func getZstdDecoder() *zstd.Decoder {
	if dec, ok := zstdDecoderPool.Get().(*zstd.Decoder); ok {
		return dec
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
	if err != nil {
		panic(err)
	}
	return dec
}

// Close releases all memory, removes any temporary file, and returns reserved
// disk budget. It is idempotent.
func (s *FramedSpool) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	s.rawBuf = nil
	s.memFrames = nil
	s.frames = nil

	var errs []error
	if s.file != nil {
		if err := s.file.Close(); err != nil {
			errs = append(errs, err)
		}
		s.file = nil
		if err := os.Remove(s.filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if s.memReserved > 0 {
		s.memoryBudget.Release(s.memReserved)
		s.memReserved = 0
	}
	if s.diskReserved > 0 {
		s.diskBudget.Release(s.diskReserved)
		s.diskReserved = 0
	}
	return stderrors.Join(errs...)
}
