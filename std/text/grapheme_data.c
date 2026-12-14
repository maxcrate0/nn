#include <stddef.h>
#include <stdint.h>

static const uint32_t grapheme_ranges[][2] = {
#include "grapheme_data.inc"
};

uint32_t nn_grapheme_properties(uint32_t scalar) {
    // Precomposed Hangul syllables: one LV followed by 27 LVT per group.
    if (scalar >= 0xAC00 && scalar <= 0xD7A3) {
        return (scalar - 0xAC00) % 28 == 0 ? 12 : 13;
    }

    size_t low = 0;
    size_t high = sizeof grapheme_ranges / sizeof grapheme_ranges[0];
    while (low < high) {
        size_t mid = low + (high - low) / 2;
        uint32_t packed = grapheme_ranges[mid][1];
        if (scalar < grapheme_ranges[mid][0]) {
            high = mid;
        } else if (scalar > (packed >> 7)) {
            low = mid + 1;
        } else {
            return packed & 0x7F;
        }
    }
    return 0;
}
