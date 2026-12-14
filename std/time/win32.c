#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <stdint.h>

void nn_win_sleep_ms(int32_t ms) {
    if (ms > 0) Sleep((DWORD)ms);
}
