package export

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func makeCompressibleData(size int) []byte {
	pattern := []byte("row_id,email,status,payload\n10001,user@example.com,ACTIVE,abcdefghijklmnopqrstuvwxyz0123456789\n")
	out := make([]byte, size)
	for i := 0; i < size; {
		n := copy(out[i:], pattern)
		// Vary a byte per chunk so every position has unique verifiable content.
		out[i] = byte('A' + (i/len(pattern))%26)
		i += n
	}
	return out
}

func readAllViaReadAt(t *testing.T, r io.ReaderAt, size int64, chunkSize int) []byte {
	t.Helper()
	out := make([]byte, 0, size)
	buf := make([]byte, chunkSize)
	for off := int64(0); off < size; {
		n, err := r.ReadAt(buf, off)
		if err != nil {
			require.ErrorIs(t, err, io.EOF)
		}
		out = append(out, buf[:n]...)
		off += int64(n)
		if err == io.EOF {
			break
		}
	}
	return out
}

func TestFramedSpoolInMemoryAndFrameBoundaries(t *testing.T) {
	const frameSize = 4096
	sizes := []int{0, 1, frameSize - 1, frameSize, frameSize + 1, 2*frameSize + frameSize/2}

	for _, disableCompression := range []bool{false, true} {
		mode := "compressed"
		if disableCompression {
			mode = "uncompressed"
		}
		for _, size := range sizes {
			t.Run(mode, func(t *testing.T) {
				tempDir := filepath.Join(t.TempDir(), "nested-not-created")
				budget := NewDiskBudget(1 << 20)
				spool := NewFramedSpool(SpoolOptions{
					TempDir:              tempDir,
					DisableCompression:   disableCompression,
					FrameSize:            frameSize,
					MaxMemoryBytes:       1 << 20,
					DiskBudget:           budget,
					FreeDiskReserveBytes: -1,
				})
				defer spool.Close()

				want := makeCompressibleData(size)
				for off := 0; off < len(want); {
					step := min(len(want)-off, 777)
					n, err := spool.Write(want[off : off+step])
					require.NoError(t, err)
					require.Equal(t, step, n)
					off += step
				}
				require.NoError(t, spool.Finish())
				require.Equal(t, int64(size), spool.Size())
				require.Nil(t, spool.file)
				require.Zero(t, budget.Used())

				_, statErr := os.Stat(tempDir)
				require.ErrorIs(t, statErr, os.ErrNotExist)

				if size == 0 {
					buf := make([]byte, 8)
					n, err := spool.ReadAt(buf, 0)
					require.Equal(t, 0, n)
					require.ErrorIs(t, err, io.EOF)
					return
				}

				require.Equal(t, want, readAllViaReadAt(t, spool, spool.Size(), frameSize))
				require.Equal(t, want, readAllViaReadAt(t, spool, spool.Size(), 333))
				require.Equal(t, want, readAllViaReadAt(t, spool, spool.Size(), frameSize+513))
			})
		}
	}
}

func TestFramedSpoolIncompressibleFallback(t *testing.T) {
	const frameSize = 4096
	data := make([]byte, frameSize*2+123)
	_, err := rand.Read(data)
	require.NoError(t, err)

	spool := NewFramedSpool(SpoolOptions{
		TempDir:              t.TempDir(),
		FrameSize:            frameSize,
		MaxMemoryBytes:       1 << 20,
		DiskBudget:           NewDiskBudget(1 << 20),
		FreeDiskReserveBytes: -1,
	})
	defer spool.Close()

	_, err = spool.Write(data)
	require.NoError(t, err)
	require.NoError(t, spool.Finish())

	// Random frames must be stored uncompressed rather than expanded.
	for i, f := range spool.frames {
		require.False(t, f.compressed, "frame %d should fall back to uncompressed", i)
		require.Equal(t, f.rawLen, f.storedLen)
	}
	require.Equal(t, data, readAllViaReadAt(t, spool, spool.Size(), frameSize))
}

func TestFramedSpoolDiskSpillAndCleanup(t *testing.T) {
	const frameSize = 8192
	for _, disableCompression := range []bool{false, true} {
		tempDir := filepath.Join(t.TempDir(), "spool-tmp")
		budget := NewDiskBudget(1 << 20)
		spool := NewFramedSpool(SpoolOptions{
			TempDir:              tempDir,
			DisableCompression:   disableCompression,
			FrameSize:            frameSize,
			MaxMemoryBytes:       256, // force spill
			DiskBudget:           budget,
			FreeDiskReserveBytes: -1,
		})

		want := makeCompressibleData(frameSize*4 + 1234)
		_, err := spool.Write(want)
		require.NoError(t, err)
		require.NoError(t, spool.Finish())

		require.NotNil(t, spool.file)
		require.Nil(t, spool.memFrames)
		require.Nil(t, spool.rawBuf)
		require.Greater(t, budget.Used(), int64(0))
		require.Equal(t, spool.fileSize, budget.Used())

		info, err := os.Stat(spool.filePath)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		require.Equal(t, tempDir, filepath.Dir(spool.filePath))

		require.Equal(t, want, readAllViaReadAt(t, spool, spool.Size(), frameSize))
		require.Equal(t, want, readAllViaReadAt(t, spool, spool.Size(), 1000))
		require.Equal(t, want, readAllViaReadAt(t, spool, spool.Size(), frameSize*2+77))

		midOff := int64(frameSize + 137)
		midBuf := make([]byte, frameSize+500)
		n, err := spool.ReadAt(midBuf, midOff)
		require.NoError(t, err)
		require.Equal(t, len(midBuf), n)
		require.Equal(t, want[midOff:midOff+int64(len(midBuf))], midBuf)

		filePath := spool.filePath
		require.NoError(t, spool.Close())
		require.NoError(t, spool.Close())
		require.Zero(t, budget.Used())

		_, statErr := os.Stat(filePath)
		require.ErrorIs(t, statErr, os.ErrNotExist)
	}
}

func TestFramedSpoolConcurrentReadAt(t *testing.T) {
	const frameSize = 4096
	cases := []struct {
		name   string
		maxMem int64
	}{
		{name: "in-memory", maxMem: 1 << 20},
		{name: "disk-spilled", maxMem: 128},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spool := NewFramedSpool(SpoolOptions{
				TempDir:              t.TempDir(),
				FrameSize:            frameSize,
				MaxMemoryBytes:       tc.maxMem,
				DiskBudget:           NewDiskBudget(1 << 20),
				FreeDiskReserveBytes: -1,
			})
			defer spool.Close()

			want := makeCompressibleData(frameSize*5 + 999)
			_, err := spool.Write(want)
			require.NoError(t, err)
			require.NoError(t, spool.Finish())

			var wg sync.WaitGroup
			for id := range 16 {
				wg.Go(func() {
					offsets := []struct {
						off int64
						ln  int
					}{
						{0, frameSize},
						{int64(frameSize), frameSize},
						{int64(id * 257), 731},
						{int64(frameSize - 100), frameSize + 250},
						{spool.Size() - 500, 800},
					}
					for _, req := range offsets {
						buf := make([]byte, req.ln)
						n, readErr := spool.ReadAt(buf, req.off)
						expectedEnd := min(req.off+int64(req.ln), int64(len(want)))
						expectedLen := int(expectedEnd - req.off)
						require.Equal(t, expectedLen, n)
						if expectedLen < req.ln {
							require.ErrorIs(t, readErr, io.EOF)
						} else {
							require.NoError(t, readErr)
						}
						require.Equal(t, want[req.off:expectedEnd], buf[:n])
					}
				})
			}
			wg.Wait()
		})
	}
}

func TestFramedSpoolReadAtSemantics(t *testing.T) {
	spool := NewFramedSpool(SpoolOptions{
		TempDir:              t.TempDir(),
		FrameSize:            16,
		MaxMemoryBytes:       1024,
		DiskBudget:           NewDiskBudget(1024),
		FreeDiskReserveBytes: -1,
	})
	defer spool.Close()

	_, err := spool.Write([]byte("0123456789abcdefghij"))
	require.NoError(t, err)

	_, err = spool.ReadAt(make([]byte, 4), 0)
	require.Error(t, err)

	require.NoError(t, spool.Finish())

	_, err = spool.ReadAt(make([]byte, 4), -1)
	require.Error(t, err)

	n, err := spool.ReadAt(nil, 0)
	require.NoError(t, err)
	require.Equal(t, 0, n)

	n, err = spool.ReadAt(nil, spool.Size())
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, 0, n)

	n, err = spool.ReadAt(make([]byte, 4), spool.Size()+5)
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, 0, n)

	buf := make([]byte, 10)
	n, err = spool.ReadAt(buf, 15)
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, 5, n)
	require.Equal(t, "fghij", string(buf[:n]))

	buf = make([]byte, 5)
	n, err = spool.ReadAt(buf, 15)
	require.NoError(t, err)
	require.Equal(t, 5, n)
	require.Equal(t, "fghij", string(buf))

	require.NoError(t, spool.Close())
	_, err = spool.ReadAt(buf, 0)
	require.ErrorIs(t, err, os.ErrClosed)
}

func TestFramedSpoolWriteAt(t *testing.T) {
	t.Run("in-memory frames, rawBuf tail, and cross-boundary", func(t *testing.T) {
		spool := NewFramedSpool(SpoolOptions{
			TempDir:              t.TempDir(),
			DisableCompression:   true,
			FrameSize:            8,
			MaxMemoryBytes:       1024,
			DiskBudget:           NewDiskBudget(1024),
			FreeDiskReserveBytes: -1,
		})
		defer spool.Close()

		data := bytes.Repeat([]byte("A"), 20) // 2 flushed frames (16 bytes) + 4 bytes in rawBuf
		_, err := spool.Write(data)
		require.NoError(t, err)
		require.Nil(t, spool.file)
		require.Len(t, spool.memFrames, 2)

		_, err = spool.WriteAt([]byte("12"), 2)
		require.NoError(t, err)
		_, err = spool.WriteAt([]byte("34"), 7)
		require.NoError(t, err)
		_, err = spool.WriteAt([]byte("56"), 15)
		require.NoError(t, err)
		_, err = spool.WriteAt([]byte("78"), 18)
		require.NoError(t, err)

		require.NoError(t, spool.Finish())
		got := make([]byte, 20)
		n, err := spool.ReadAt(got, 0)
		require.NoError(t, err)
		require.Equal(t, 20, n)
		require.Equal(t, "AA12AAA34AAAAAA56A78", string(got))
	})

	t.Run("spilled disk frames and rawBuf tail", func(t *testing.T) {
		spool := NewFramedSpool(SpoolOptions{
			TempDir:              t.TempDir(),
			DisableCompression:   true,
			FrameSize:            8,
			MaxMemoryBytes:       8, // spills on frame 2
			DiskBudget:           NewDiskBudget(1024),
			FreeDiskReserveBytes: -1,
		})
		defer spool.Close()

		_, err := spool.Write(bytes.Repeat([]byte("B"), 20))
		require.NoError(t, err)
		require.NotNil(t, spool.file)

		_, err = spool.WriteAt([]byte("XY"), 1)
		require.NoError(t, err)
		_, err = spool.WriteAt([]byte("ZW"), 7) // across disk frame 0 -> disk frame 1
		require.NoError(t, err)
		_, err = spool.WriteAt([]byte("PQ"), 15) // across disk frame 1 -> rawBuf
		require.NoError(t, err)
		_, err = spool.WriteAt([]byte("RS"), 18) // inside rawBuf
		require.NoError(t, err)

		require.NoError(t, spool.Finish())
		got := make([]byte, 20)
		_, err = spool.ReadAt(got, 0)
		require.NoError(t, err)
		require.Equal(t, "BXYBBBBZWBBBBBBPQBRS", string(got))
	})

	t.Run("errors on compressed, out of bounds, and finished", func(t *testing.T) {
		comp := NewFramedSpool(SpoolOptions{TempDir: t.TempDir(), FrameSize: 16, FreeDiskReserveBytes: -1})
		defer comp.Close()
		_, err := comp.Write([]byte("hello"))
		require.NoError(t, err)
		_, err = comp.WriteAt([]byte("x"), 0)
		require.Error(t, err)

		uncomp := NewFramedSpool(SpoolOptions{
			TempDir:              t.TempDir(),
			DisableCompression:   true,
			FrameSize:            16,
			FreeDiskReserveBytes: -1,
		})
		defer uncomp.Close()
		_, err = uncomp.Write([]byte("hello"))
		require.NoError(t, err)
		_, err = uncomp.WriteAt([]byte("x"), -1)
		require.Error(t, err)
		_, err = uncomp.WriteAt([]byte("xx"), 4)
		require.Error(t, err)

		require.NoError(t, uncomp.Finish())
		_, err = uncomp.WriteAt([]byte("x"), 0)
		require.Error(t, err)
	})
}

func TestFramedSpoolGuardrails(t *testing.T) {
	t.Run("MaxLogicalBytes exceeded", func(t *testing.T) {
		spool := NewFramedSpool(SpoolOptions{
			TempDir:              t.TempDir(),
			FrameSize:            64,
			MaxLogicalBytes:      100,
			DiskBudget:           NewDiskBudget(1024),
			FreeDiskReserveBytes: -1,
		})
		defer spool.Close()

		_, err := spool.Write(make([]byte, 60))
		require.NoError(t, err)
		_, err = spool.Write(make([]byte, 41))
		require.ErrorIs(t, err, ErrExportLimitExceeded)
	})

	t.Run("DiskBudget exceeded on initial spill and subsequent frame", func(t *testing.T) {
		budget := NewDiskBudget(100)
		spool := NewFramedSpool(SpoolOptions{
			TempDir:              t.TempDir(),
			DisableCompression:   true,
			FrameSize:            60,
			MaxMemoryBytes:       60,
			DiskBudget:           budget,
			FreeDiskReserveBytes: -1,
		})

		// Frame 1 (60 bytes) stays in memory.
		_, err := spool.Write(make([]byte, 60))
		require.NoError(t, err)
		require.Zero(t, budget.Used())

		// Frame 2 triggers spill of 120 bytes > 100 byte DiskBudget.
		_, err = spool.Write(make([]byte, 60))
		require.ErrorIs(t, err, ErrExportLimitExceeded)
		require.Zero(t, budget.Used())
		require.NoError(t, spool.Close())
		require.Zero(t, budget.Used())

		// Now allow initial spill (120 bytes) but reject frame 3 (180 > 150).
		budget2 := NewDiskBudget(150)
		spool2 := NewFramedSpool(SpoolOptions{
			TempDir:              t.TempDir(),
			DisableCompression:   true,
			FrameSize:            60,
			MaxMemoryBytes:       60,
			DiskBudget:           budget2,
			FreeDiskReserveBytes: -1,
		})
		_, err = spool2.Write(make([]byte, 120))
		require.NoError(t, err)
		require.Equal(t, int64(120), budget2.Used())

		_, err = spool2.Write(make([]byte, 60))
		require.ErrorIs(t, err, ErrExportLimitExceeded)
		require.Equal(t, int64(120), budget2.Used())
		require.NoError(t, spool2.Close())
		require.Zero(t, budget2.Used())
	})

	t.Run("StatfsFreeBytes below FreeDiskReserveBytes", func(t *testing.T) {
		budget := NewDiskBudget(1 << 20)
		statfsCalled := false
		spool := NewFramedSpool(SpoolOptions{
			TempDir:              filepath.Join(t.TempDir(), "must-exist-before-statfs"),
			DisableCompression:   true,
			FrameSize:            100,
			MaxMemoryBytes:       50,
			DiskBudget:           budget,
			FreeDiskReserveBytes: 500,
			StatfsFreeBytes: func(dir string) (int64, error) {
				statfsCalled = true
				info, err := os.Stat(dir)
				require.NoError(t, err)
				require.True(t, info.IsDir())
				return 550, nil // 550 - 100 = 450 < 500 reserve
			},
		})
		defer spool.Close()

		_, err := spool.Write(make([]byte, 100))
		require.True(t, statfsCalled)
		require.ErrorIs(t, err, ErrExportLimitExceeded)
		require.Zero(t, budget.Used())
	})

	t.Run("StatfsFreeBytes error releases budget", func(t *testing.T) {
		budget := NewDiskBudget(1 << 20)
		sentinel := errors.New("statfs failed")
		spool := NewFramedSpool(SpoolOptions{
			TempDir:              t.TempDir(),
			DisableCompression:   true,
			FrameSize:            100,
			MaxMemoryBytes:       50,
			DiskBudget:           budget,
			FreeDiskReserveBytes: 500,
			StatfsFreeBytes: func(string) (int64, error) {
				return 0, sentinel
			},
		})
		defer spool.Close()

		_, err := spool.Write(make([]byte, 100))
		require.ErrorIs(t, err, sentinel)
		require.Zero(t, budget.Used())
	})
}

func TestCleanupOrphanedSpools(t *testing.T) {
	t.Run("non-existent directory succeeds", func(t *testing.T) {
		require.NoError(t, CleanupOrphanedSpools(filepath.Join(t.TempDir(), "missing")))
	})

	t.Run("removes export-* regular files only", func(t *testing.T) {
		dir := t.TempDir()
		orphan1 := filepath.Join(dir, "export-123")
		orphan2 := filepath.Join(dir, "export-abc.tmp")
		keepFile := filepath.Join(dir, "other-file")
		keepDir := filepath.Join(dir, "export-subdir")

		require.NoError(t, os.WriteFile(orphan1, []byte("a"), 0o600))
		require.NoError(t, os.WriteFile(orphan2, []byte("b"), 0o600))
		require.NoError(t, os.WriteFile(keepFile, []byte("c"), 0o600))
		require.NoError(t, os.Mkdir(keepDir, 0o700))

		require.NoError(t, CleanupOrphanedSpools(dir))

		_, err := os.Stat(orphan1)
		require.ErrorIs(t, err, os.ErrNotExist)
		_, err = os.Stat(orphan2)
		require.ErrorIs(t, err, os.ErrNotExist)
		_, err = os.Stat(keepFile)
		require.NoError(t, err)
		_, err = os.Stat(keepDir)
		require.NoError(t, err)
	})
}

func TestDefaultStatfsFreeBytes(t *testing.T) {
	free, err := defaultStatfsFreeBytes(t.TempDir())
	require.NoError(t, err)
	require.Greater(t, free, int64(0))
}

func TestStatfsAvailableBytes(t *testing.T) {
	tests := []struct {
		name   string
		bavail uint64
		bsize  int64
		want   int64
	}{
		{name: "wrapped minus one", bavail: ^uint64(0), bsize: 4096, want: 0},
		{name: "wrapped min int64", bavail: 1 << 63, bsize: 4096, want: 0},
		{name: "zero blocks", bavail: 0, bsize: 4096, want: 0},
		{name: "non-positive block size", bavail: 1024, bsize: 0, want: 0},
		{name: "negative block size", bavail: 1024, bsize: -4096, want: 0},
		{name: "normal blocks", bavail: 1000, bsize: 4096, want: 4096000},
		{name: "max non-overflow boundary", bavail: uint64(math.MaxInt64 / 4096), bsize: 4096, want: (math.MaxInt64 / 4096) * 4096},
		{name: "positive overflow clamped", bavail: uint64(math.MaxInt64/4096) + 1, bsize: 4096, want: math.MaxInt64},
		{name: "max int64 blocks clamped", bavail: math.MaxInt64, bsize: 4096, want: math.MaxInt64},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, statfsAvailableBytes(tc.bavail, tc.bsize))
		})
	}
}

func TestFramedSpoolSpillToDiskRollback(t *testing.T) {
	enospc := errors.New("no space left on device")
	for _, failAtCall := range []int{2, 3} {
		name := "fail on existing memFrame"
		if failAtCall == 3 {
			name = "fail on newFrame"
		}
		t.Run(name, func(t *testing.T) {
			tempDir := t.TempDir()
			budget := NewDiskBudget(1 << 20)
			spool := NewFramedSpool(SpoolOptions{
				TempDir:              tempDir,
				DisableCompression:   true,
				FrameSize:            32,
				MaxMemoryBytes:       64, // 2 frames stay in RAM, 3rd triggers spill
				DiskBudget:           budget,
				FreeDiskReserveBytes: -1,
			})
			defer spool.Close()

			calls := 0
			spool.writeFileAt = func(f *os.File, p []byte, off int64) (int, error) {
				calls++
				if calls == failAtCall {
					return 0, enospc
				}
				return f.WriteAt(p, off)
			}

			_, err := spool.Write(bytes.Repeat([]byte("A"), 64))
			require.NoError(t, err)
			require.Nil(t, spool.file)
			require.Len(t, spool.memFrames, 2)

			_, err = spool.Write(bytes.Repeat([]byte("B"), 32))
			require.ErrorIs(t, err, enospc)

			require.Nil(t, spool.file)
			require.Empty(t, spool.filePath)
			require.Zero(t, spool.fileSize)
			require.Zero(t, spool.diskReserved)
			require.Zero(t, budget.Used())
			require.Len(t, spool.memFrames, 2)
			require.Len(t, spool.frames, 2)
			for i, f := range spool.frames {
				require.Zero(t, f.diskOffset, "frame %d diskOffset must remain 0", i)
			}

			entries, err := os.ReadDir(tempDir)
			require.NoError(t, err)
			require.Empty(t, entries)
		})
	}
}

func TestFramedSpoolTruncatedFileReturnsUnexpectedEOF(t *testing.T) {
	for _, disableCompression := range []bool{false, true} {
		mode := "compressed"
		if disableCompression {
			mode = "uncompressed"
		}
		t.Run(mode, func(t *testing.T) {
			spool := NewFramedSpool(SpoolOptions{
				TempDir:              t.TempDir(),
				DisableCompression:   disableCompression,
				FrameSize:            4096,
				MaxMemoryBytes:       128,
				DiskBudget:           NewDiskBudget(1 << 20),
				FreeDiskReserveBytes: -1,
			})
			defer spool.Close()

			_, err := spool.Write(makeCompressibleData(4096*2 + 512))
			require.NoError(t, err)
			require.NoError(t, spool.Finish())
			require.NotNil(t, spool.file)

			// Truncate the backing file so ReadAt hits premature EOF on the spilled frame.
			require.NoError(t, os.Truncate(spool.filePath, 10))

			buf := make([]byte, 4096)
			_, err = spool.ReadAt(buf, 0)
			require.ErrorIs(t, err, io.ErrUnexpectedEOF)
			require.False(t, errors.Is(err, io.EOF))

			_, err = spool.ReadAt(buf, 4096)
			require.ErrorIs(t, err, io.ErrUnexpectedEOF)
			require.False(t, errors.Is(err, io.EOF))
		})
	}
}

func TestMemoryBudgetReserveReleaseConcurrent(t *testing.T) {
	zero := NewMemoryBudget(-10)
	require.Zero(t, zero.Limit())
	require.False(t, zero.Reserve(1))
	require.True(t, zero.Reserve(0))
	require.True(t, zero.Reserve(-5))
	zero.Release(0)
	zero.Release(-5)
	require.Zero(t, zero.Used())

	budget := NewMemoryBudget(100)
	require.Equal(t, int64(100), budget.Limit())
	require.True(t, budget.Reserve(60))
	require.False(t, budget.Reserve(41))
	require.True(t, budget.Reserve(40))
	require.Equal(t, int64(100), budget.Used())
	budget.Release(100)
	require.Zero(t, budget.Used())

	const workers = 16
	const iterations = 200
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range iterations {
				if budget.Reserve(17) {
					require.LessOrEqual(t, budget.Used(), budget.Limit())
					budget.Release(17)
				}
			}
		})
	}
	wg.Wait()
	require.Zero(t, budget.Used())
}

func TestFramedSpoolSharedMemoryBudget(t *testing.T) {
	tempDir := t.TempDir()
	memBudget := NewMemoryBudget(160)
	diskBudget := NewDiskBudget(1 << 20)

	newSpool := func(frameSize int) *FramedSpool {
		return NewFramedSpool(SpoolOptions{
			TempDir:              tempDir,
			DisableCompression:   true,
			FrameSize:            frameSize,
			MemoryBudget:         memBudget,
			DiskBudget:           diskBudget,
			FreeDiskReserveBytes: -1,
		})
	}

	// Spool 1 fits inside the shared memory budget (100/160 B).
	s1 := newSpool(64)
	defer s1.Close()
	data1 := bytes.Repeat([]byte("1"), 100)
	_, err := s1.Write(data1)
	require.NoError(t, err)
	require.NoError(t, s1.Finish())
	require.True(t, s1.InMemory())
	require.Equal(t, int64(100), memBudget.Used())
	require.Zero(t, diskBudget.Used())

	// Spool 2's first 64 B frame exceeds the remaining 60 B and spills immediately.
	s2 := newSpool(64)
	defer s2.Close()
	data2 := bytes.Repeat([]byte("2"), 128)
	_, err = s2.Write(data2)
	require.NoError(t, err)
	require.NoError(t, s2.Finish())
	require.False(t, s2.InMemory())
	require.Equal(t, int64(100), memBudget.Used())
	require.Equal(t, int64(128), diskBudget.Used())

	// Spool 2b reserves one 40 B frame in RAM, then spills on the second 40 B frame
	// and releases its 40 B RAM reservation back to the shared budget.
	s2b := newSpool(40)
	defer s2b.Close()
	data2b := bytes.Repeat([]byte("b"), 80)
	_, err = s2b.Write(data2b[:40])
	require.NoError(t, err)
	require.True(t, s2b.InMemory())
	require.Equal(t, int64(140), memBudget.Used())
	_, err = s2b.Write(data2b[40:])
	require.NoError(t, err)
	require.NoError(t, s2b.Finish())
	require.False(t, s2b.InMemory())
	require.Equal(t, int64(100), memBudget.Used())
	require.Equal(t, int64(128+80), diskBudget.Used())

	// Spool 3 fits in the remaining 60 B (50 B) and stays in RAM.
	s3 := newSpool(64)
	defer s3.Close()
	data3 := bytes.Repeat([]byte("3"), 50)
	_, err = s3.Write(data3)
	require.NoError(t, err)
	require.NoError(t, s3.Finish())
	require.True(t, s3.InMemory())
	require.Equal(t, int64(150), memBudget.Used())
	require.Equal(t, int64(128+80), diskBudget.Used())

	require.Equal(t, data1, readAllViaReadAt(t, s1, s1.Size(), 64))
	require.Equal(t, data2, readAllViaReadAt(t, s2, s2.Size(), 64))
	require.Equal(t, data2b, readAllViaReadAt(t, s2b, s2b.Size(), 40))
	require.Equal(t, data3, readAllViaReadAt(t, s3, s3.Size(), 64))

	for _, sp := range []*FramedSpool{s1, s2, s2b, s3} {
		require.NoError(t, sp.Close())
		require.NoError(t, sp.Close())
		require.False(t, sp.InMemory())
	}
	require.Zero(t, memBudget.Used())
	require.Zero(t, diskBudget.Used())
	entries, err := os.ReadDir(tempDir)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestFramedSpoolSharedMemoryBudgetRollbackOnSpillFailure(t *testing.T) {
	tempDir := t.TempDir()
	memBudget := NewMemoryBudget(64)
	diskBudget := NewDiskBudget(32)

	s1 := NewFramedSpool(SpoolOptions{
		TempDir:              tempDir,
		DisableCompression:   true,
		FrameSize:            64,
		MemoryBudget:         memBudget,
		DiskBudget:           diskBudget,
		FreeDiskReserveBytes: -1,
	})
	_, err := s1.Write(bytes.Repeat([]byte("A"), 64))
	require.NoError(t, err)
	require.True(t, s1.InMemory())
	require.Equal(t, int64(64), memBudget.Used())

	// Second frame cannot fit in RAM and fails disk reservation; existing RAM stays accounted until Close.
	_, err = s1.Write(bytes.Repeat([]byte("B"), 64))
	require.ErrorIs(t, err, ErrExportLimitExceeded)
	require.True(t, s1.InMemory())
	require.Equal(t, int64(64), memBudget.Used())
	require.Zero(t, diskBudget.Used())

	// A second spool sharing the exhausted budgets fails cleanly without corrupting memBudget.
	s2 := NewFramedSpool(SpoolOptions{
		TempDir:              tempDir,
		DisableCompression:   true,
		FrameSize:            64,
		MemoryBudget:         memBudget,
		DiskBudget:           diskBudget,
		FreeDiskReserveBytes: -1,
	})
	_, err = s2.Write(bytes.Repeat([]byte("C"), 64))
	require.ErrorIs(t, err, ErrExportLimitExceeded)
	require.Equal(t, int64(64), memBudget.Used())
	require.Zero(t, diskBudget.Used())

	require.NoError(t, s2.Close())
	require.Equal(t, int64(64), memBudget.Used())
	require.NoError(t, s1.Close())
	require.Zero(t, memBudget.Used())
	require.Zero(t, diskBudget.Used())
}
