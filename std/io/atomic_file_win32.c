#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <stddef.h>
#include <stdlib.h>
#include <string.h>
#include <wchar.h>

static volatile LONG staging_counter;

static HANDLE create_staging_file(WCHAR *path, WCHAR *name, const WCHAR *destination_name) {
    static const WCHAR hex[] = L"0123456789abcdef";
    DWORD seed = GetCurrentProcessId() ^ GetTickCount();
    for (int attempt = 0; attempt < 128; ++attempt) {
        DWORD id = seed + (DWORD)InterlockedIncrement(&staging_counter);
        // Use an 8.3 name so creation doesn't introduce a second, short alias.
        memcpy(name, L"nn000000.tmp", sizeof(L"nn000000.tmp"));
        for (int digit = 0; digit < 6; ++digit) {
            name[7 - digit] = hex[id & 15];
            id >>= 4;
        }
        int comparison = CompareStringOrdinal(name, -1, destination_name, -1, TRUE);
        if (comparison == 0) break;
        if (comparison == CSTR_EQUAL) continue;
        HANDLE file = CreateFileW(path, GENERIC_WRITE | DELETE, 0, NULL, CREATE_NEW,
                                  FILE_ATTRIBUTE_NORMAL, NULL);
        if (file != INVALID_HANDLE_VALUE) return file;
        DWORD error = GetLastError();
        if (error != ERROR_FILE_EXISTS && error != ERROR_ALREADY_EXISTS) break;
    }
    return INVALID_HANDLE_VALUE;
}

static BOOL write_and_flush(HANDLE file, const unsigned char *data, size_t len) {
    while (len != 0) {
        DWORD chunk = len > 1024 * 1024 ? 1024 * 1024 : (DWORD)len;
        DWORD written;
        if (!WriteFile(file, data, chunk, &written, NULL) || written == 0) return FALSE;
        data += written;
        len -= written;
    }
    return FlushFileBuffers(file);
}

int nn_win_atomic_write_file(const unsigned char *path, size_t path_len,
                             const unsigned char *data, size_t len) {
    if (!path || path_len == 0 || path_len > 4 * 32767 ||
        (!data && len != 0) || memchr(path, '\0', path_len)) return 0;

    int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, (const char *)path,
                                (int)path_len, NULL, 0);
    if (n == 0 || n > 32767) return 0;
    WCHAR *input = malloc(((size_t)n + 1) * sizeof(WCHAR));
    if (!input) return 0;

    BOOL committed = FALSE;
    FILE_RENAME_INFO *rename = NULL;
    WCHAR *staging = NULL;
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, (const char *)path,
                             (int)path_len, input, n)) goto done;
    input[n] = L'\0';
    // Disallow directory spellings that Win32 could normalize into a filename.
    if (wcschr(L" ./\\", input[n - 1])) goto done;

    DWORD capacity = GetFullPathNameW(input, 0, NULL, NULL);
    if (capacity == 0 || capacity > 32768) goto done;
    DWORD rename_size = (DWORD)(sizeof(*rename) + capacity * sizeof(WCHAR));
    rename = calloc(1, rename_size);
    if (!rename) goto done;
    WCHAR *name = NULL;
    DWORD full_len = GetFullPathNameW(input, capacity, rename->FileName, &name);
    if (full_len <= 3 || full_len >= capacity || !name || !*name) goto done;

    // Only ordinary drive paths; no device namespaces, UNC, streams or wildcards.
    WCHAR *full = rename->FileName;
    if (full[1] != L':' || full[2] != L'\\' || wcspbrk(full + 3, L":*?")) goto done;
    if (wcschr(L" .", full[full_len - 1])) goto done;
    size_t parent_len = (size_t)(name - full);
    staging = malloc(parent_len * sizeof(WCHAR) + sizeof(L"nn000000.tmp"));
    if (!staging) goto done;
    memcpy(staging, full, parent_len * sizeof(WCHAR));

    HANDLE file = create_staging_file(staging, staging + parent_len, name);
    if (file == INVALID_HANDLE_VALUE) goto done;
    if (write_and_flush(file, data, len)) {
        rename->ReplaceIfExists = TRUE;
        rename->FileNameLength = full_len * sizeof(WCHAR);
        committed = SetFileInformationByHandle(file, FileRenameInfo, rename, rename_size);
    }
    if (!committed) {
        // Dispose of the object we opened, never a potentially reused pathname.
        FILE_DISPOSITION_INFO disposition = { TRUE };
        SetFileInformationByHandle(file, FileDispositionInfo, &disposition, sizeof(disposition));
    }
    CloseHandle(file);

done:
    free(staging);
    free(rename);
    free(input);
    return committed != FALSE;
}
