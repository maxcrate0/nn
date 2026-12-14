#define COBJMACROS
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <mmsystem.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mfreadwrite.h>
#include <math.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <stdio.h>

#define NN_AUDIO_SAMPLE_RATE 44100
#define NN_AUDIO_CHANNELS    2
#define NN_AUDIO_BUF_FRAMES  1024
#define NN_AUDIO_NUM_BUFS    3
#define NN_AUDIO_MAX_VOICES  32

typedef struct {
    int16_t* frames;
    uint32_t frame_count;
    int32_t  orig_sample_rate;
    int32_t  orig_channels;
} NNSound;

typedef struct {
    NNSound* sound;
    uint32_t pos;
    float    volume;
    float    pan;
    int32_t  loop;
    int32_t  paused;
    int32_t  active;
    int32_t  own_sound;
    int32_t  generation;
} NNVoice;

typedef struct {
    int32_t          initialized;
    int32_t          mf_started;
    volatile int32_t running;
    HWAVEOUT         hwo;
    HANDLE           event;
    HANDLE           thread;
    CRITICAL_SECTION lock;
    WAVEHDR          hdrs[NN_AUDIO_NUM_BUFS];
    int16_t*         bufs[NN_AUDIO_NUM_BUFS];
    NNVoice          voices[NN_AUDIO_MAX_VOICES];
    float            master_volume;
    int32_t          next_gen;
    int32_t          mix_scratch[NN_AUDIO_BUF_FRAMES * NN_AUDIO_CHANNELS];
} NNAudioState;

static NNAudioState g_audio = {0};

static float nn_clampf(float v, float lo, float hi) {
    if (v < lo) return lo;
    if (v > hi) return hi;
    return v;
}

static void nn_mix_buffer(int16_t* out) {
    memset(g_audio.mix_scratch, 0, sizeof(g_audio.mix_scratch));

    EnterCriticalSection(&g_audio.lock);
    float master = g_audio.master_volume;
    for (int v = 0; v < NN_AUDIO_MAX_VOICES; v++) {
        NNVoice* voice = &g_audio.voices[v];
        if (!voice->active || voice->paused || !voice->sound || !voice->sound->frames || voice->sound->frame_count == 0) {
            continue;
        }
        NNSound* snd = voice->sound;
        float gain = voice->volume * master;
        float pan = nn_clampf(voice->pan, -1.0f, 1.0f);
        float gain_l = gain * (pan <= 0.0f ? 1.0f : (1.0f - pan));
        float gain_r = gain * (pan >= 0.0f ? 1.0f : (1.0f + pan));
        int32_t igain_l = (int32_t)(gain_l * 256.0f);
        int32_t igain_r = (int32_t)(gain_r * 256.0f);

        if (igain_l <= 0 && igain_r <= 0) {
            if (!voice->loop) {
                voice->pos += NN_AUDIO_BUF_FRAMES;
                if (voice->pos >= snd->frame_count) {
                    voice->active = 0;
                    if (voice->own_sound) {
                        free(snd->frames);
                        free(snd);
                    }
                    voice->sound = NULL;
                    voice->own_sound = 0;
                }
            } else {
                voice->pos = (voice->pos + NN_AUDIO_BUF_FRAMES) % snd->frame_count;
            }
            continue;
        }

        for (uint32_t i = 0; i < NN_AUDIO_BUF_FRAMES; i++) {
            if (voice->pos >= snd->frame_count) {
                if (voice->loop) {
                    voice->pos = 0;
                } else {
                    voice->active = 0;
                    if (voice->own_sound) {
                        free(snd->frames);
                        free(snd);
                    }
                    voice->sound = NULL;
                    voice->own_sound = 0;
                    break;
                }
            }
            uint32_t sidx = voice->pos * 2;
            g_audio.mix_scratch[i * 2]     += ((int32_t)snd->frames[sidx]     * igain_l) >> 8;
            g_audio.mix_scratch[i * 2 + 1] += ((int32_t)snd->frames[sidx + 1] * igain_r) >> 8;
            voice->pos++;
        }
    }
    LeaveCriticalSection(&g_audio.lock);

    for (uint32_t i = 0; i < NN_AUDIO_BUF_FRAMES * NN_AUDIO_CHANNELS; i++) {
        int32_t s = g_audio.mix_scratch[i];
        if (s > 32767) s = 32767;
        if (s < -32768) s = -32768;
        out[i] = (int16_t)s;
    }
}

static DWORD WINAPI nn_audio_thread(LPVOID param) {
    (void)param;
    while (g_audio.running) {
        WaitForSingleObject(g_audio.event, 50);
        if (!g_audio.running) break;

        for (int i = 0; i < NN_AUDIO_NUM_BUFS; i++) {
            if (g_audio.hdrs[i].dwFlags & WHDR_DONE) {
                nn_mix_buffer(g_audio.bufs[i]);
                g_audio.hdrs[i].dwFlags &= ~WHDR_DONE;
                waveOutWrite(g_audio.hwo, &g_audio.hdrs[i], sizeof(WAVEHDR));
            }
        }
    }
    return 0;
}

int32_t nn_audio_init(void) {
    if (g_audio.initialized) {
        return 1;
    }

    memset(&g_audio, 0, sizeof(g_audio));
    g_audio.master_volume = 1.0f;
    g_audio.next_gen = 1;
    InitializeCriticalSection(&g_audio.lock);

    g_audio.event = CreateEventA(NULL, FALSE, FALSE, NULL);
    if (!g_audio.event) {
        DeleteCriticalSection(&g_audio.lock);
        return 0;
    }

    WAVEFORMATEX wfx;
    memset(&wfx, 0, sizeof(wfx));
    wfx.wFormatTag      = WAVE_FORMAT_PCM;
    wfx.nChannels       = NN_AUDIO_CHANNELS;
    wfx.nSamplesPerSec  = NN_AUDIO_SAMPLE_RATE;
    wfx.wBitsPerSample  = 16;
    wfx.nBlockAlign     = (wfx.nChannels * wfx.wBitsPerSample) / 8;
    wfx.nAvgBytesPerSec = wfx.nSamplesPerSec * wfx.nBlockAlign;

    MMRESULT res = waveOutOpen(
        &g_audio.hwo,
        WAVE_MAPPER,
        &wfx,
        (DWORD_PTR)g_audio.event,
        0,
        CALLBACK_EVENT
    );
    if (res != MMSYSERR_NOERROR) {
        CloseHandle(g_audio.event);
        DeleteCriticalSection(&g_audio.lock);
        memset(&g_audio, 0, sizeof(g_audio));
        return 0;
    }

    size_t buf_bytes = (size_t)NN_AUDIO_BUF_FRAMES * NN_AUDIO_CHANNELS * sizeof(int16_t);
    for (int i = 0; i < NN_AUDIO_NUM_BUFS; i++) {
        g_audio.bufs[i] = (int16_t*)calloc(1, buf_bytes);
        if (!g_audio.bufs[i]) {
            for (int j = 0; j < i; j++) {
                waveOutUnprepareHeader(g_audio.hwo, &g_audio.hdrs[j], sizeof(WAVEHDR));
                free(g_audio.bufs[j]);
            }
            waveOutClose(g_audio.hwo);
            CloseHandle(g_audio.event);
            DeleteCriticalSection(&g_audio.lock);
            memset(&g_audio, 0, sizeof(g_audio));
            return 0;
        }
        memset(&g_audio.hdrs[i], 0, sizeof(WAVEHDR));
        g_audio.hdrs[i].lpData         = (LPSTR)g_audio.bufs[i];
        g_audio.hdrs[i].dwBufferLength = (DWORD)buf_bytes;
        waveOutPrepareHeader(g_audio.hwo, &g_audio.hdrs[i], sizeof(WAVEHDR));
        waveOutWrite(g_audio.hwo, &g_audio.hdrs[i], sizeof(WAVEHDR));
    }

    g_audio.running = 1;
    g_audio.initialized = 1;
    g_audio.thread = CreateThread(NULL, 0, nn_audio_thread, NULL, 0, NULL);
    return 1;
}

void nn_audio_shutdown(void) {
    if (!g_audio.initialized) return;

    g_audio.running = 0;
    SetEvent(g_audio.event);
    if (g_audio.thread) {
        WaitForSingleObject(g_audio.thread, 2000);
        CloseHandle(g_audio.thread);
        g_audio.thread = NULL;
    }

    waveOutReset(g_audio.hwo);
    for (int i = 0; i < NN_AUDIO_NUM_BUFS; i++) {
        waveOutUnprepareHeader(g_audio.hwo, &g_audio.hdrs[i], sizeof(WAVEHDR));
        free(g_audio.bufs[i]);
        g_audio.bufs[i] = NULL;
    }
    waveOutClose(g_audio.hwo);
    CloseHandle(g_audio.event);

    EnterCriticalSection(&g_audio.lock);
    for (int v = 0; v < NN_AUDIO_MAX_VOICES; v++) {
        if (g_audio.voices[v].active && g_audio.voices[v].own_sound && g_audio.voices[v].sound) {
            free(g_audio.voices[v].sound->frames);
            free(g_audio.voices[v].sound);
        }
        memset(&g_audio.voices[v], 0, sizeof(NNVoice));
    }
    LeaveCriticalSection(&g_audio.lock);

    if (g_audio.mf_started) {
        MFShutdown();
    }
    DeleteCriticalSection(&g_audio.lock);
    memset(&g_audio, 0, sizeof(g_audio));
}

static uint16_t nn_rd_u16(const uint8_t* p) {
    return (uint16_t)p[0] | ((uint16_t)p[1] << 8);
}

static uint32_t nn_rd_u32(const uint8_t* p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}

static NNSound* nn_load_wav_fast(const char* cpath) {
    FILE* f = fopen(cpath, "rb");
    if (!f) return NULL;

    fseek(f, 0, SEEK_END);
    long fsize = ftell(f);
    fseek(f, 0, SEEK_SET);
    if (fsize < 44) { fclose(f); return NULL; }

    uint8_t* data = (uint8_t*)malloc((size_t)fsize);
    if (!data) { fclose(f); return NULL; }
    if (fread(data, 1, (size_t)fsize, f) != (size_t)fsize) {
        free(data); fclose(f); return NULL;
    }
    fclose(f);

    if (memcmp(data, "RIFF", 4) != 0 || memcmp(data + 8, "WAVE", 4) != 0) {
        free(data);
        return NULL;
    }

    uint16_t audio_fmt = 0, channels = 0, bits_per_sample = 0;
    uint32_t sample_rate = 0, pcm_size = 0;
    const uint8_t* pcm_data = NULL;

    size_t pos = 12;
    while (pos + 8 <= (size_t)fsize) {
        const uint8_t* chunk = data + pos;
        uint32_t chunk_size = nn_rd_u32(chunk + 4);
        pos += 8;
        if (pos + chunk_size > (size_t)fsize) chunk_size = (uint32_t)((size_t)fsize - pos);
        if (memcmp(chunk, "fmt ", 4) == 0 && chunk_size >= 16) {
            audio_fmt       = nn_rd_u16(data + pos);
            channels        = nn_rd_u16(data + pos + 2);
            sample_rate     = nn_rd_u32(data + pos + 4);
            bits_per_sample = nn_rd_u16(data + pos + 14);
        } else if (memcmp(chunk, "data", 4) == 0) {
            pcm_data = data + pos;
            pcm_size = chunk_size;
        }
        pos += chunk_size + (chunk_size & 1u);
    }

    if (audio_fmt != 1 || !pcm_data || pcm_size == 0 ||
        (channels != 1 && channels != 2) ||
        (bits_per_sample != 8 && bits_per_sample != 16) ||
        sample_rate == 0) {
        free(data);
        return NULL;
    }

    uint32_t bytes_per_frame = (uint32_t)channels * (uint32_t)(bits_per_sample / 8);
    uint32_t src_frames = pcm_size / bytes_per_frame;
    if (src_frames == 0) { free(data); return NULL; }

    uint32_t dst_frames = (uint32_t)(((uint64_t)src_frames * NN_AUDIO_SAMPLE_RATE) / sample_rate);
    if (dst_frames == 0) dst_frames = 1;

    int16_t* out_frames = (int16_t*)malloc((size_t)dst_frames * NN_AUDIO_CHANNELS * sizeof(int16_t));
    if (!out_frames) { free(data); return NULL; }

    for (uint32_t i = 0; i < dst_frames; i++) {
        uint32_t src_idx = (uint32_t)(((uint64_t)i * sample_rate) / NN_AUDIO_SAMPLE_RATE);
        if (src_idx >= src_frames) src_idx = src_frames - 1;

        int16_t l = 0, r = 0;
        const uint8_t* p = pcm_data + (size_t)src_idx * bytes_per_frame;
        if (bits_per_sample == 8) {
            l = (int16_t)(((int32_t)p[0] - 128) << 8);
            r = (channels == 2) ? (int16_t)(((int32_t)p[1] - 128) << 8) : l;
        } else {
            l = (int16_t)nn_rd_u16(p);
            r = (channels == 2) ? (int16_t)nn_rd_u16(p + 2) : l;
        }
        out_frames[i * 2]     = l;
        out_frames[i * 2 + 1] = r;
    }
    free(data);

    NNSound* snd = (NNSound*)malloc(sizeof(NNSound));
    if (!snd) { free(out_frames); return NULL; }
    snd->frames           = out_frames;
    snd->frame_count      = dst_frames;
    snd->orig_sample_rate = (int32_t)sample_rate;
    snd->orig_channels    = (int32_t)channels;
    return snd;
}

// Decodificador via Windows Media Foundation (MP3, AAC, M4A, FLAC, WMA, WAV comprimido)
static NNSound* nn_load_mf(const char* cpath) {
    HRESULT hr = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED);
    if (FAILED(hr) && hr != RPC_E_CHANGED_MODE) return NULL;

    if (!g_audio.mf_started) {
        if (FAILED(MFStartup(MF_VERSION, MFSTARTUP_NOSOCKET))) return NULL;
        g_audio.mf_started = 1;
    }

    int wlen = MultiByteToWideChar(CP_UTF8, 0, cpath, -1, NULL, 0);
    if (wlen <= 0) return NULL;
    wchar_t* wpath = (wchar_t*)malloc((size_t)wlen * sizeof(wchar_t));
    if (!wpath) return NULL;
    MultiByteToWideChar(CP_UTF8, 0, cpath, -1, wpath, wlen);

    IMFSourceReader* reader = NULL;
    IMFMediaType* out_type = NULL;
    int16_t* pcm_buf = NULL;
    size_t pcm_cap_frames = 0;
    size_t pcm_frames = 0;
    NNSound* snd = NULL;

    hr = MFCreateSourceReaderFromURL(wpath, NULL, &reader);
    free(wpath);
    if (FAILED(hr) || !reader) goto cleanup;

    hr = IMFSourceReader_SetStreamSelection(reader, (DWORD)MF_SOURCE_READER_ALL_STREAMS, FALSE);
    if (FAILED(hr)) goto cleanup;
    hr = IMFSourceReader_SetStreamSelection(reader, (DWORD)MF_SOURCE_READER_FIRST_AUDIO_STREAM, TRUE);
    if (FAILED(hr)) goto cleanup;

    hr = MFCreateMediaType(&out_type);
    if (FAILED(hr) || !out_type) goto cleanup;
    IMFMediaType_SetGUID(out_type, &MF_MT_MAJOR_TYPE, &MFMediaType_Audio);
    IMFMediaType_SetGUID(out_type, &MF_MT_SUBTYPE, &MFAudioFormat_PCM);
    IMFMediaType_SetUINT32(out_type, &MF_MT_AUDIO_NUM_CHANNELS, NN_AUDIO_CHANNELS);
    IMFMediaType_SetUINT32(out_type, &MF_MT_AUDIO_SAMPLES_PER_SECOND, NN_AUDIO_SAMPLE_RATE);
    IMFMediaType_SetUINT32(out_type, &MF_MT_AUDIO_BITS_PER_SAMPLE, 16);
    IMFMediaType_SetUINT32(out_type, &MF_MT_AUDIO_BLOCK_ALIGNMENT, 4);
    IMFMediaType_SetUINT32(out_type, &MF_MT_AUDIO_AVG_BYTES_PER_SECOND, NN_AUDIO_SAMPLE_RATE * 4);

    hr = IMFSourceReader_SetCurrentMediaType(reader, (DWORD)MF_SOURCE_READER_FIRST_AUDIO_STREAM, NULL, out_type);
    if (FAILED(hr)) goto cleanup;

    while (1) {
        DWORD flags = 0;
        IMFSample* sample = NULL;
        hr = IMFSourceReader_ReadSample(reader, (DWORD)MF_SOURCE_READER_FIRST_AUDIO_STREAM, 0, NULL, &flags, NULL, &sample);
        if (FAILED(hr)) {
            if (sample) IMFSample_Release(sample);
            break;
        }
        if (flags & MF_SOURCE_READERF_ENDOFSTREAM) {
            if (sample) IMFSample_Release(sample);
            break;
        }
        if (!sample) continue;

        IMFMediaBuffer* buffer = NULL;
        if (SUCCEEDED(IMFSample_ConvertToContiguousBuffer(sample, &buffer)) && buffer) {
            BYTE* ptr = NULL;
            DWORD len = 0;
            if (SUCCEEDED(IMFMediaBuffer_Lock(buffer, &ptr, NULL, &len)) && ptr && len >= 4) {
                size_t frames = (size_t)len / 4;
                if (pcm_frames + frames > pcm_cap_frames) {
                    size_t new_cap = pcm_cap_frames == 0 ? 44100 : pcm_cap_frames * 2;
                    while (new_cap < pcm_frames + frames) new_cap *= 2;
                    int16_t* nb = (int16_t*)realloc(pcm_buf, new_cap * NN_AUDIO_CHANNELS * sizeof(int16_t));
                    if (!nb) {
                        IMFMediaBuffer_Unlock(buffer);
                        IMFMediaBuffer_Release(buffer);
                        IMFSample_Release(sample);
                        goto cleanup;
                    }
                    pcm_buf = nb;
                    pcm_cap_frames = new_cap;
                }
                memcpy(pcm_buf + pcm_frames * 2, ptr, frames * 4);
                pcm_frames += frames;
                IMFMediaBuffer_Unlock(buffer);
            }
            IMFMediaBuffer_Release(buffer);
        }
        IMFSample_Release(sample);
    }

    if (pcm_frames > 0 && pcm_buf) {
        snd = (NNSound*)malloc(sizeof(NNSound));
        if (snd) {
            snd->frames           = pcm_buf;
            snd->frame_count      = (uint32_t)pcm_frames;
            snd->orig_sample_rate = NN_AUDIO_SAMPLE_RATE;
            snd->orig_channels    = NN_AUDIO_CHANNELS;
            pcm_buf = NULL;
        }
    }

cleanup:
    if (pcm_buf) free(pcm_buf);
    if (out_type) IMFMediaType_Release(out_type);
    if (reader) IMFSourceReader_Release(reader);
    return snd;
}

void* nn_sound_load(const uint8_t* path, int32_t path_len, int32_t* out_sr, int32_t* out_ch, float* out_dur) {
    if (out_sr)  *out_sr = 0;
    if (out_ch)  *out_ch = 0;
    if (out_dur) *out_dur = 0.0f;
    if (!path || path_len <= 0) return NULL;

    char* cpath = (char*)malloc((size_t)path_len + 1);
    if (!cpath) return NULL;
    memcpy(cpath, path, (size_t)path_len);
    cpath[path_len] = '\0';

    NNSound* snd = nn_load_wav_fast(cpath);
    if (!snd) {
        snd = nn_load_mf(cpath);
    }
    free(cpath);
    if (!snd) return NULL;

    if (out_sr)  *out_sr  = snd->orig_sample_rate;
    if (out_ch)  *out_ch  = snd->orig_channels;
    if (out_dur) *out_dur = (float)snd->frame_count / (float)NN_AUDIO_SAMPLE_RATE;
    return snd;
}

void nn_sound_free(void* handle) {
    NNSound* snd = (NNSound*)handle;
    if (!snd) return;

    if (g_audio.initialized) {
        EnterCriticalSection(&g_audio.lock);
        for (int v = 0; v < NN_AUDIO_MAX_VOICES; v++) {
            if (g_audio.voices[v].active && g_audio.voices[v].sound == snd) {
                g_audio.voices[v].active = 0;
                g_audio.voices[v].sound  = NULL;
            }
        }
        LeaveCriticalSection(&g_audio.lock);
    }

    free(snd->frames);
    free(snd);
}

static int32_t nn_encode_voice_handle(int idx, int32_t gen) {
    return ((gen & 0xFFFF) << 8) | (idx & 0xFF);
}

static NNVoice* nn_lookup_voice_locked(int32_t voice_handle) {
    if (voice_handle < 0) return NULL;
    int idx = voice_handle & 0xFF;
    int32_t gen = (voice_handle >> 8) & 0xFFFF;
    if (idx >= NN_AUDIO_MAX_VOICES) return NULL;
    NNVoice* v = &g_audio.voices[idx];
    if (!v->active || v->generation != gen) return NULL;
    return v;
}

static int32_t nn_play_internal(NNSound* snd, float volume, int32_t loop, int32_t own_sound) {
    if (!g_audio.initialized || !snd || !snd->frames || snd->frame_count == 0) {
        if (own_sound && snd) {
            free(snd->frames);
            free(snd);
        }
        return -1;
    }

    EnterCriticalSection(&g_audio.lock);
    int slot = -1;
    for (int v = 0; v < NN_AUDIO_MAX_VOICES; v++) {
        if (!g_audio.voices[v].active) {
            slot = v;
            break;
        }
    }
    if (slot < 0) {
        LeaveCriticalSection(&g_audio.lock);
        if (own_sound) {
            free(snd->frames);
            free(snd);
        }
        return -1;
    }

    int32_t gen = g_audio.next_gen++;
    if (g_audio.next_gen > 0x7FFF) g_audio.next_gen = 1;

    g_audio.voices[slot].sound      = snd;
    g_audio.voices[slot].pos        = 0;
    g_audio.voices[slot].volume     = nn_clampf(volume, 0.0f, 2.0f);
    g_audio.voices[slot].pan        = 0.0f;
    g_audio.voices[slot].loop       = loop ? 1 : 0;
    g_audio.voices[slot].paused     = 0;
    g_audio.voices[slot].active     = 1;
    g_audio.voices[slot].own_sound  = own_sound ? 1 : 0;
    g_audio.voices[slot].generation = gen;
    LeaveCriticalSection(&g_audio.lock);

    return nn_encode_voice_handle(slot, gen);
}

int32_t nn_sound_play(void* handle, float volume, int32_t loop) {
    return nn_play_internal((NNSound*)handle, volume, loop, 0);
}

int32_t nn_audio_play_tone(float freq_hz, int32_t duration_ms, int32_t wave_type, float volume) {
    if (!g_audio.initialized || duration_ms <= 0) return -1;
    uint32_t frames = (uint32_t)(((uint64_t)duration_ms * NN_AUDIO_SAMPLE_RATE) / 1000);
    if (frames == 0) frames = 1;

    int16_t* pcm = (int16_t*)malloc((size_t)frames * NN_AUDIO_CHANNELS * sizeof(int16_t));
    if (!pcm) return -1;

    uint32_t rng = 0x12345678u;
    const float two_pi = 6.28318530718f;
    for (uint32_t i = 0; i < frames; i++) {
        float t = (float)i / (float)NN_AUDIO_SAMPLE_RATE;
        float phase = fmodf(t * freq_hz, 1.0f);
        float s = 0.0f;
        if (wave_type == 0) {
            s = sinf(two_pi * freq_hz * t);
        } else if (wave_type == 1) {
            s = (phase < 0.5f) ? 0.7f : -0.7f;
        } else if (wave_type == 2) {
            s = 1.0f - 4.0f * fabsf(phase - 0.5f);
        } else {
            rng ^= rng << 13;
            rng ^= rng >> 17;
            rng ^= rng << 5;
            s = ((float)(rng & 0xFFFF) / 32767.5f) - 1.0f;
        }

        float env = 1.0f;
        uint32_t fade = frames / 10;
        if (fade > 440) fade = 440;
        if (fade > 0 && i < fade) {
            env = (float)i / (float)fade;
        } else if (fade > 0 && i > frames - fade) {
            env = (float)(frames - i) / (float)fade;
        }
        int16_t sample = (int16_t)(s * env * 20000.0f);
        pcm[i * 2]     = sample;
        pcm[i * 2 + 1] = sample;
    }

    NNSound* snd = (NNSound*)malloc(sizeof(NNSound));
    if (!snd) { free(pcm); return -1; }
    snd->frames           = pcm;
    snd->frame_count      = frames;
    snd->orig_sample_rate = NN_AUDIO_SAMPLE_RATE;
    snd->orig_channels    = NN_AUDIO_CHANNELS;
    return nn_play_internal(snd, volume, 0, 1);
}

void nn_audio_stop_voice(int32_t voice_handle) {
    if (!g_audio.initialized) return;
    EnterCriticalSection(&g_audio.lock);
    NNVoice* v = nn_lookup_voice_locked(voice_handle);
    if (v) {
        v->active = 0;
        if (v->own_sound && v->sound) {
            free(v->sound->frames);
            free(v->sound);
        }
        v->sound = NULL;
        v->own_sound = 0;
    }
    LeaveCriticalSection(&g_audio.lock);
}

void nn_audio_stop_all(void) {
    if (!g_audio.initialized) return;
    EnterCriticalSection(&g_audio.lock);
    for (int i = 0; i < NN_AUDIO_MAX_VOICES; i++) {
        NNVoice* v = &g_audio.voices[i];
        if (v->active && v->own_sound && v->sound) {
            free(v->sound->frames);
            free(v->sound);
        }
        memset(v, 0, sizeof(NNVoice));
    }
    LeaveCriticalSection(&g_audio.lock);
}

void nn_audio_pause_voice(int32_t voice_handle, int32_t paused) {
    if (!g_audio.initialized) return;
    EnterCriticalSection(&g_audio.lock);
    NNVoice* v = nn_lookup_voice_locked(voice_handle);
    if (v) v->paused = paused ? 1 : 0;
    LeaveCriticalSection(&g_audio.lock);
}

void nn_audio_pause_all(int32_t paused) {
    if (!g_audio.initialized) return;
    EnterCriticalSection(&g_audio.lock);
    for (int i = 0; i < NN_AUDIO_MAX_VOICES; i++) {
        if (g_audio.voices[i].active) {
            g_audio.voices[i].paused = paused ? 1 : 0;
        }
    }
    LeaveCriticalSection(&g_audio.lock);
}

void nn_audio_set_master_volume(float volume) {
    if (!g_audio.initialized) return;
    EnterCriticalSection(&g_audio.lock);
    g_audio.master_volume = nn_clampf(volume, 0.0f, 2.0f);
    LeaveCriticalSection(&g_audio.lock);
}

void nn_audio_set_voice_volume(int32_t voice_handle, float volume) {
    if (!g_audio.initialized) return;
    EnterCriticalSection(&g_audio.lock);
    NNVoice* v = nn_lookup_voice_locked(voice_handle);
    if (v) v->volume = nn_clampf(volume, 0.0f, 2.0f);
    LeaveCriticalSection(&g_audio.lock);
}

void nn_audio_set_voice_pan(int32_t voice_handle, float pan) {
    if (!g_audio.initialized) return;
    EnterCriticalSection(&g_audio.lock);
    NNVoice* v = nn_lookup_voice_locked(voice_handle);
    if (v) v->pan = nn_clampf(pan, -1.0f, 1.0f);
    LeaveCriticalSection(&g_audio.lock);
}

float nn_audio_get_voice_pos_sec(int32_t voice_handle) {
    if (!g_audio.initialized) return 0.0f;
    EnterCriticalSection(&g_audio.lock);
    NNVoice* v = nn_lookup_voice_locked(voice_handle);
    float sec = v ? ((float)v->pos / (float)NN_AUDIO_SAMPLE_RATE) : 0.0f;
    LeaveCriticalSection(&g_audio.lock);
    return sec;
}

void nn_audio_seek_voice(int32_t voice_handle, float sec) {
    if (!g_audio.initialized) return;
    if (sec < 0.0f) sec = 0.0f;
    EnterCriticalSection(&g_audio.lock);
    NNVoice* v = nn_lookup_voice_locked(voice_handle);
    if (v && v->sound && v->sound->frame_count > 0) {
        uint32_t frame = (uint32_t)(sec * (float)NN_AUDIO_SAMPLE_RATE);
        if (frame >= v->sound->frame_count) {
            frame = v->sound->frame_count - 1;
        }
        v->pos = frame;
    }
    LeaveCriticalSection(&g_audio.lock);
}

int32_t nn_audio_is_playing(int32_t voice_handle) {
    if (!g_audio.initialized) return 0;
    EnterCriticalSection(&g_audio.lock);
    NNVoice* v = nn_lookup_voice_locked(voice_handle);
    int32_t active = (v && !v->paused) ? 1 : 0;
    LeaveCriticalSection(&g_audio.lock);
    return active;
}
