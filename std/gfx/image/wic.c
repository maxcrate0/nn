#define COBJMACROS
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <wincodec.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

static IWICImagingFactory* nn_wic_factory(void) {
    static IWICImagingFactory* factory = NULL;
    if (factory != NULL) {
        return factory;
    }
    HRESULT hr = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED);
    if (FAILED(hr) && hr != RPC_E_CHANGED_MODE) {
        return NULL;
    }
    hr = CoCreateInstance(
        &CLSID_WICImagingFactory,
        NULL,
        CLSCTX_INPROC_SERVER,
        &IID_IWICImagingFactory,
        (void**)&factory
    );
    if (FAILED(hr)) {
        factory = NULL;
    }
    return factory;
}

static uint32_t* nn_wic_decode_decoder(IWICImagingFactory* factory, IWICBitmapDecoder* decoder, int32_t* out_w, int32_t* out_h) {
    IWICBitmapFrameDecode* frame = NULL;
    IWICFormatConverter* converter = NULL;
    uint32_t* pixels = NULL;

    HRESULT hr = IWICBitmapDecoder_GetFrame(decoder, 0, &frame);
    if (FAILED(hr) || !frame) goto cleanup;

    UINT w = 0, h = 0;
    hr = IWICBitmapFrameDecode_GetSize(frame, &w, &h);
    if (FAILED(hr) || w == 0 || h == 0) goto cleanup;

    hr = IWICImagingFactory_CreateFormatConverter(factory, &converter);
    if (FAILED(hr) || !converter) goto cleanup;

    hr = IWICFormatConverter_Initialize(
        converter,
        (IWICBitmapSource*)frame,
        &GUID_WICPixelFormat32bppBGRA,
        WICBitmapDitherTypeNone,
        NULL,
        0.0,
        WICBitmapPaletteTypeMedianCut
    );
    if (FAILED(hr)) goto cleanup;

    size_t stride = (size_t)w * 4;
    size_t total_bytes = stride * (size_t)h;
    pixels = (uint32_t*)malloc(total_bytes);
    if (!pixels) goto cleanup;

    hr = IWICFormatConverter_CopyPixels(
        converter,
        NULL,
        (UINT)stride,
        (UINT)total_bytes,
        (BYTE*)pixels
    );
    if (FAILED(hr)) {
        free(pixels);
        pixels = NULL;
        goto cleanup;
    }

    if (out_w) *out_w = (int32_t)w;
    if (out_h) *out_h = (int32_t)h;

cleanup:
    if (converter) IWICFormatConverter_Release(converter);
    if (frame) IWICBitmapFrameDecode_Release(frame);
    return pixels;
}

uint32_t* nn_img_load(const uint8_t* path, int32_t path_len, int32_t* out_w, int32_t* out_h) {
    if (out_w) *out_w = 0;
    if (out_h) *out_h = 0;
    if (!path || path_len <= 0) return NULL;

    IWICImagingFactory* factory = nn_wic_factory();
    if (!factory) return NULL;

    char* utf8 = (char*)malloc((size_t)path_len + 1);
    if (!utf8) return NULL;
    memcpy(utf8, path, (size_t)path_len);
    utf8[path_len] = '\0';

    int wlen = MultiByteToWideChar(CP_UTF8, 0, utf8, -1, NULL, 0);
    if (wlen <= 0) {
        free(utf8);
        return NULL;
    }
    wchar_t* wpath = (wchar_t*)malloc((size_t)wlen * sizeof(wchar_t));
    if (!wpath) {
        free(utf8);
        return NULL;
    }
    MultiByteToWideChar(CP_UTF8, 0, utf8, -1, wpath, wlen);
    free(utf8);

    IWICBitmapDecoder* decoder = NULL;
    HRESULT hr = IWICImagingFactory_CreateDecoderFromFilename(
        factory,
        wpath,
        NULL,
        GENERIC_READ,
        WICDecodeMetadataCacheOnLoad,
        &decoder
    );
    free(wpath);
    if (FAILED(hr) || !decoder) return NULL;

    uint32_t* pixels = nn_wic_decode_decoder(factory, decoder, out_w, out_h);
    IWICBitmapDecoder_Release(decoder);
    return pixels;
}

uint32_t* nn_img_load_mem(const uint8_t* data, size_t len, int32_t* out_w, int32_t* out_h) {
    if (out_w) *out_w = 0;
    if (out_h) *out_h = 0;
    if (!data || len == 0) return NULL;

    IWICImagingFactory* factory = nn_wic_factory();
    if (!factory) return NULL;

    IWICStream* stream = NULL;
    IWICBitmapDecoder* decoder = NULL;
    uint32_t* pixels = NULL;

    HRESULT hr = IWICImagingFactory_CreateStream(factory, &stream);
    if (FAILED(hr) || !stream) goto cleanup;

    hr = IWICStream_InitializeFromMemory(stream, (BYTE*)data, (DWORD)len);
    if (FAILED(hr)) goto cleanup;

    hr = IWICImagingFactory_CreateDecoderFromStream(
        factory,
        (IStream*)stream,
        NULL,
        WICDecodeMetadataCacheOnLoad,
        &decoder
    );
    if (FAILED(hr) || !decoder) goto cleanup;

    pixels = nn_wic_decode_decoder(factory, decoder, out_w, out_h);

cleanup:
    if (decoder) IWICBitmapDecoder_Release(decoder);
    if (stream) IWICStream_Release(stream);
    return pixels;
}
