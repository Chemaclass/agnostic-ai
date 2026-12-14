package testutil

import (
	"encoding/binary"
	"testing"

	"golang.org/x/sys/windows"
)

func ImportSourceAliasReparseTag(t *testing.T, alias string) uint32 {
	t.Helper()
	path, err := windows.UTF16PtrFromString(alias)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(path, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(handle) }()
	data := make([]byte, windows.MAXIMUM_REPARSE_DATA_BUFFER_SIZE)
	var returned uint32
	if err := windows.DeviceIoControl(handle, windows.FSCTL_GET_REPARSE_POINT, nil, 0, &data[0], uint32(len(data)), &returned, nil); err != nil {
		t.Fatal(err)
	}
	if returned < 8 {
		t.Fatalf("short reparse data: %d bytes", returned)
	}
	return binary.LittleEndian.Uint32(data)
}
