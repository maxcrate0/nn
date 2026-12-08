#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <GL/gl.h>
#include <math.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#ifndef GL_BGRA
#define GL_BGRA 0x80E1
#endif
#ifndef GL_CLAMP_TO_EDGE
#define GL_CLAMP_TO_EDGE 0x812F
#endif

typedef BOOL (WINAPI *PFNWGLSWAPINTERVALEXTPROC)(int interval);

#define NN_CHAR_BUF_CAP 128

typedef struct {
    HWND hwnd;
    HDC hdc;
    int32_t width;
    int32_t height;
    int32_t should_close;

    uint8_t keys_curr[256];
    uint8_t keys_prev[256];
    uint8_t key_repeat[256];

    int32_t mouse_x;
    int32_t mouse_y;
    uint8_t mouse_curr[3];
    uint8_t mouse_prev[3];
    int32_t wheel_delta;

    int32_t char_buf[NN_CHAR_BUF_CAP];
    int32_t char_head;
    int32_t char_tail;

    LARGE_INTEGER freq;
    LARGE_INTEGER start_time;

    HGLRC hglrc;
    GLuint tex_id;
    int32_t tex_w;
    int32_t tex_h;
    int32_t gpu_enabled;
    int32_t vsync;
    PFNWGLSWAPINTERVALEXTPROC wglSwapInterval;
    char gpu_name[128];
} NNWinState;

static void nn_init_gl(NNWinState* st) {
    st->gpu_enabled = 0;
    memcpy(st->gpu_name, "GDI Software", 13);

    PIXELFORMATDESCRIPTOR pfd;
    memset(&pfd, 0, sizeof(pfd));
    pfd.nSize = sizeof(pfd);
    pfd.nVersion = 1;
    pfd.dwFlags = PFD_DRAW_TO_WINDOW | PFD_SUPPORT_OPENGL | PFD_DOUBLEBUFFER;
    pfd.iPixelType = PFD_TYPE_RGBA;
    pfd.cColorBits = 32;
    pfd.cAlphaBits = 8;
    pfd.iLayerType = PFD_MAIN_PLANE;

    int pf = ChoosePixelFormat(st->hdc, &pfd);
    if (pf == 0) return;
    if (!SetPixelFormat(st->hdc, pf, &pfd)) return;

    HGLRC rc = wglCreateContext(st->hdc);
    if (!rc) return;
    if (!wglMakeCurrent(st->hdc, rc)) {
        wglDeleteContext(rc);
        return;
    }

    st->hglrc = rc;
    st->gpu_enabled = 1;
    st->vsync = 1;

    const char* renderer = (const char*)glGetString(GL_RENDERER);
    if (renderer && renderer[0] != '\0') {
        size_t len = strlen(renderer);
        if (len >= sizeof(st->gpu_name)) len = sizeof(st->gpu_name) - 1;
        memcpy(st->gpu_name, renderer, len);
        st->gpu_name[len] = '\0';
    } else {
        memcpy(st->gpu_name, "OpenGL GPU", 11);
    }

    st->wglSwapInterval = (PFNWGLSWAPINTERVALEXTPROC)wglGetProcAddress("wglSwapIntervalEXT");
    if (st->wglSwapInterval) {
        st->wglSwapInterval(1);
    }

    glGenTextures(1, &st->tex_id);
    glBindTexture(GL_TEXTURE_2D, st->tex_id);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
    glBindTexture(GL_TEXTURE_2D, 0);
}

static void nn_push_char(NNWinState* st, int32_t ch) {
    int32_t next = (st->char_head + 1) % NN_CHAR_BUF_CAP;
    if (next != st->char_tail) {
        st->char_buf[st->char_head] = ch;
        st->char_head = next;
    }
}

static LRESULT CALLBACK nn_wnd_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    NNWinState* st = (NNWinState*)GetWindowLongPtrA(hwnd, GWLP_USERDATA);
    if (!st) {
        return DefWindowProcA(hwnd, msg, wp, lp);
    }

    switch (msg) {
    case WM_CLOSE:
        st->should_close = 1;
        return 0;
    case WM_DESTROY:
        st->should_close = 1;
        PostQuitMessage(0);
        return 0;
    case WM_SIZE:
        st->width = (int32_t)(LOWORD(lp));
        st->height = (int32_t)(HIWORD(lp));
        if (st->width < 1) st->width = 1;
        if (st->height < 1) st->height = 1;
        return 0;
    case WM_KEYDOWN:
    case WM_SYSKEYDOWN:
        if (wp < 256) {
            st->keys_curr[wp] = 1;
            st->key_repeat[wp] = 1;
        }
        return 0;
    case WM_KEYUP:
    case WM_SYSKEYUP:
        if (wp < 256) {
            st->keys_curr[wp] = 0;
        }
        return 0;
    case WM_CHAR:
        if (wp >= 32 && wp < 127) {
            nn_push_char(st, (int32_t)wp);
        }
        return 0;
    case WM_MOUSEMOVE:
        st->mouse_x = (int32_t)(int16_t)LOWORD(lp);
        st->mouse_y = (int32_t)(int16_t)HIWORD(lp);
        return 0;
    case WM_LBUTTONDOWN:
        st->mouse_curr[0] = 1;
        SetCapture(hwnd);
        return 0;
    case WM_LBUTTONUP:
        st->mouse_curr[0] = 0;
        ReleaseCapture();
        return 0;
    case WM_RBUTTONDOWN:
        st->mouse_curr[1] = 1;
        return 0;
    case WM_RBUTTONUP:
        st->mouse_curr[1] = 0;
        return 0;
    case WM_MBUTTONDOWN:
        st->mouse_curr[2] = 1;
        return 0;
    case WM_MBUTTONUP:
        st->mouse_curr[2] = 0;
        return 0;
    case WM_MOUSEWHEEL:
        st->wheel_delta += (int32_t)(GET_WHEEL_DELTA_WPARAM(wp)) / WHEEL_DELTA;
        return 0;
    case WM_ERASEBKGND:
        return 1;
    }
    return DefWindowProcA(hwnd, msg, wp, lp);
}

void* nn_win_create(const char* title, int32_t title_len, int32_t width, int32_t height) {
    static int registered = 0;
    HINSTANCE hInst = GetModuleHandleA(NULL);
    const char* clsName = "NN_GFX_WINDOW_CLASS";

    if (!registered) {
        WNDCLASSEXA wc;
        memset(&wc, 0, sizeof(wc));
        wc.cbSize = sizeof(wc);
        wc.style = CS_HREDRAW | CS_VREDRAW | CS_OWNDC;
        wc.lpfnWndProc = nn_wnd_proc;
        wc.hInstance = hInst;
        wc.hCursor = LoadCursorA(NULL, IDC_ARROW);
        wc.lpszClassName = clsName;
        RegisterClassExA(&wc);
        registered = 1;
    }

    NNWinState* st = (NNWinState*)calloc(1, sizeof(NNWinState));
    if (!st) return NULL;
    st->width = width > 0 ? width : 800;
    st->height = height > 0 ? height : 600;
    QueryPerformanceFrequency(&st->freq);
    QueryPerformanceCounter(&st->start_time);

    char title_buf[256];
    int32_t copy_len = title_len < 255 ? title_len : 255;
    if (title && copy_len > 0) {
        memcpy(title_buf, title, (size_t)copy_len);
    }
    title_buf[copy_len > 0 ? copy_len : 0] = '\0';

    RECT rc = { 0, 0, st->width, st->height };
    DWORD style = WS_OVERLAPPEDWINDOW;
    AdjustWindowRect(&rc, style, FALSE);

    HWND hwnd = CreateWindowExA(
        0, clsName, title_buf, style,
        CW_USEDEFAULT, CW_USEDEFAULT,
        rc.right - rc.left, rc.bottom - rc.top,
        NULL, NULL, hInst, NULL
    );
    if (!hwnd) {
        free(st);
        return NULL;
    }

    st->hwnd = hwnd;
    st->hdc = GetDC(hwnd);
    SetWindowLongPtrA(hwnd, GWLP_USERDATA, (LONG_PTR)st);
    nn_init_gl(st);
    ShowWindow(hwnd, SW_SHOW);
    UpdateWindow(hwnd);
    return st;
}

void nn_win_destroy(void* win) {
    NNWinState* st = (NNWinState*)win;
    if (!st) return;
    if (st->gpu_enabled && st->hglrc) {
        wglMakeCurrent(st->hdc, st->hglrc);
        if (st->tex_id) {
            glDeleteTextures(1, &st->tex_id);
            st->tex_id = 0;
        }
        wglMakeCurrent(NULL, NULL);
        wglDeleteContext(st->hglrc);
        st->hglrc = NULL;
    }
    if (st->hwnd) {
        if (st->hdc) ReleaseDC(st->hwnd, st->hdc);
        DestroyWindow(st->hwnd);
    }
    free(st);
}

int32_t nn_win_poll(void* win) {
    NNWinState* st = (NNWinState*)win;
    if (!st) return 0;

    memcpy(st->keys_prev, st->keys_curr, 256);
    memset(st->key_repeat, 0, 256);
    memcpy(st->mouse_prev, st->mouse_curr, 3);
    st->wheel_delta = 0;

    MSG msg;
    while (PeekMessageA(&msg, NULL, 0, 0, PM_REMOVE)) {
        if (msg.message == WM_QUIT) {
            st->should_close = 1;
        }
        TranslateMessage(&msg);
        DispatchMessageA(&msg);
    }
    return st->should_close ? 0 : 1;
}

void nn_win_present(void* win, const uint32_t* pixels, int32_t w, int32_t h) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->hdc || !pixels || w <= 0 || h <= 0) return;

    if (st->gpu_enabled && st->hglrc) {
        wglMakeCurrent(st->hdc, st->hglrc);
        glViewport(0, 0, st->width, st->height);
        glDisable(GL_SCISSOR_TEST);
        glDisable(GL_BLEND);
        glDisable(GL_DEPTH_TEST);

        glMatrixMode(GL_PROJECTION);
        glLoadIdentity();
        glOrtho(0.0, 1.0, 1.0, 0.0, -1.0, 1.0);
        glMatrixMode(GL_MODELVIEW);
        glLoadIdentity();

        glEnable(GL_TEXTURE_2D);
        glBindTexture(GL_TEXTURE_2D, st->tex_id);
        glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
        if (w != st->tex_w || h != st->tex_h) {
            glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_BGRA, GL_UNSIGNED_BYTE, pixels);
            st->tex_w = w;
            st->tex_h = h;
        } else {
            glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, w, h, GL_BGRA, GL_UNSIGNED_BYTE, pixels);
        }

        glColor4f(1.0f, 1.0f, 1.0f, 1.0f);
        glBegin(GL_QUADS);
        glTexCoord2f(0.0f, 0.0f); glVertex2f(0.0f, 0.0f);
        glTexCoord2f(1.0f, 0.0f); glVertex2f(1.0f, 0.0f);
        glTexCoord2f(1.0f, 1.0f); glVertex2f(1.0f, 1.0f);
        glTexCoord2f(0.0f, 1.0f); glVertex2f(0.0f, 1.0f);
        glEnd();

        glBindTexture(GL_TEXTURE_2D, 0);
        glDisable(GL_TEXTURE_2D);
        SwapBuffers(st->hdc);
        return;
    }

    BITMAPINFO bmi;
    memset(&bmi, 0, sizeof(bmi));
    bmi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
    bmi.bmiHeader.biWidth = w;
    bmi.bmiHeader.biHeight = -h; // top-down DIB
    bmi.bmiHeader.biPlanes = 1;
    bmi.bmiHeader.biBitCount = 32;
    bmi.bmiHeader.biCompression = BI_RGB;

    StretchDIBits(
        st->hdc,
        0, 0, st->width, st->height,
        0, 0, w, h,
        pixels, &bmi, DIB_RGB_COLORS, SRCCOPY
    );
}

void nn_win_set_title(void* win, const char* title, int32_t title_len) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->hwnd) return;
    char buf[256];
    int32_t copy_len = title_len < 255 ? title_len : 255;
    if (title && copy_len > 0) memcpy(buf, title, (size_t)copy_len);
    buf[copy_len > 0 ? copy_len : 0] = '\0';
    SetWindowTextA(st->hwnd, buf);
}

int32_t nn_win_width(void* win) {
    NNWinState* st = (NNWinState*)win;
    return st ? st->width : 0;
}

int32_t nn_win_height(void* win) {
    NNWinState* st = (NNWinState*)win;
    return st ? st->height : 0;
}

int32_t nn_win_key_down(void* win, int32_t vk) {
    NNWinState* st = (NNWinState*)win;
    if (!st || vk < 0 || vk >= 256) return 0;
    return st->keys_curr[vk] ? 1 : 0;
}

int32_t nn_win_key_pressed(void* win, int32_t vk) {
    NNWinState* st = (NNWinState*)win;
    if (!st || vk < 0 || vk >= 256) return 0;
    return st->key_repeat[vk] ? 1 : 0;
}

int32_t nn_win_char_pop(void* win) {
    NNWinState* st = (NNWinState*)win;
    if (!st || st->char_tail == st->char_head) return 0;
    int32_t ch = st->char_buf[st->char_tail];
    st->char_tail = (st->char_tail + 1) % NN_CHAR_BUF_CAP;
    return ch;
}

int32_t nn_win_mouse_x(void* win) {
    NNWinState* st = (NNWinState*)win;
    return st ? st->mouse_x : 0;
}

int32_t nn_win_mouse_y(void* win) {
    NNWinState* st = (NNWinState*)win;
    return st ? st->mouse_y : 0;
}

int32_t nn_win_mouse_down(void* win, int32_t btn) {
    NNWinState* st = (NNWinState*)win;
    if (!st || btn < 0 || btn >= 3) return 0;
    return st->mouse_curr[btn] ? 1 : 0;
}

int32_t nn_win_mouse_pressed(void* win, int32_t btn) {
    NNWinState* st = (NNWinState*)win;
    if (!st || btn < 0 || btn >= 3) return 0;
    return (st->mouse_curr[btn] && !st->mouse_prev[btn]) ? 1 : 0;
}

int32_t nn_win_mouse_released(void* win, int32_t btn) {
    NNWinState* st = (NNWinState*)win;
    if (!st || btn < 0 || btn >= 3) return 0;
    return (!st->mouse_curr[btn] && st->mouse_prev[btn]) ? 1 : 0;
}

int32_t nn_win_mouse_wheel(void* win) {
    NNWinState* st = (NNWinState*)win;
    return st ? st->wheel_delta : 0;
}

double nn_win_time(void* win) {
    NNWinState* st = (NNWinState*)win;
    if (!st || st->freq.QuadPart == 0) return 0.0;
    LARGE_INTEGER now;
    QueryPerformanceCounter(&now);
    return (double)(now.QuadPart - st->start_time.QuadPart) / (double)st->freq.QuadPart;
}

void nn_win_sleep_ms(int32_t ms) {
    if (ms > 0) Sleep((DWORD)ms);
}

int32_t nn_win_is_gpu(void* win) {
    NNWinState* st = (NNWinState*)win;
    return (st && st->gpu_enabled) ? 1 : 0;
}

void nn_win_set_vsync(void* win, int32_t enabled) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || !st->hglrc) return;
    st->vsync = enabled ? 1 : 0;
    if (st->wglSwapInterval) {
        wglMakeCurrent(st->hdc, st->hglrc);
        st->wglSwapInterval(st->vsync);
    }
}

int32_t nn_win_gpu_name(void* win, char* out_buf, int32_t cap) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !out_buf || cap <= 0) return 0;
    int32_t len = (int32_t)strlen(st->gpu_name);
    if (len > cap - 1) len = cap - 1;
    memcpy(out_buf, st->gpu_name, (size_t)len);
    out_buf[len] = '\0';
    return len;
}

static inline void nn_gl_color(uint32_t argb) {
    glColor4ub(
        (GLubyte)((argb >> 16) & 0xFF),
        (GLubyte)((argb >> 8) & 0xFF),
        (GLubyte)(argb & 0xFF),
        (GLubyte)((argb >> 24) & 0xFF)
    );
}

void nn_gpu_begin(void* win) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || !st->hglrc) return;
    wglMakeCurrent(st->hdc, st->hglrc);
    glViewport(0, 0, st->width, st->height);
    glDisable(GL_DEPTH_TEST);
    glDisable(GL_TEXTURE_2D);
    glDisable(GL_SCISSOR_TEST);
    glEnable(GL_BLEND);
    glBlendFunc(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA);

    glMatrixMode(GL_PROJECTION);
    glLoadIdentity();
    glOrtho(0.0, (double)st->width, (double)st->height, 0.0, -1.0, 1.0);
    glMatrixMode(GL_MODELVIEW);
    glLoadIdentity();
}

void nn_gpu_end(void* win) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || !st->hglrc) return;
    glDisable(GL_SCISSOR_TEST);
    SwapBuffers(st->hdc);
}

void nn_gpu_clear(void* win, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled) return;
    float r = (float)((argb >> 16) & 0xFF) / 255.0f;
    float g = (float)((argb >> 8) & 0xFF) / 255.0f;
    float b = (float)(argb & 0xFF) / 255.0f;
    float a = (float)((argb >> 24) & 0xFF) / 255.0f;
    glClearColor(r, g, b, a);
    glClear(GL_COLOR_BUFFER_BIT);
}

void nn_gpu_set_clip(void* win, int32_t x, int32_t y, int32_t w, int32_t h) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled) return;
    if (w < 0) w = 0;
    if (h < 0) h = 0;
    int32_t gl_y = st->height - (y + h);
    if (gl_y < 0) {
        h += gl_y;
        gl_y = 0;
    }
    if (h < 0) h = 0;
    glEnable(GL_SCISSOR_TEST);
    glScissor(x, gl_y, w, h);
}

void nn_gpu_reset_clip(void* win) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled) return;
    glDisable(GL_SCISSOR_TEST);
}

void nn_gpu_fill_rect(void* win, int32_t x, int32_t y, int32_t w, int32_t h, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || w <= 0 || h <= 0) return;
    nn_gl_color(argb);
    glBegin(GL_QUADS);
    glVertex2i(x, y);
    glVertex2i(x + w, y);
    glVertex2i(x + w, y + h);
    glVertex2i(x, y + h);
    glEnd();
}

void nn_gpu_fill_rect_gradient_v(void* win, int32_t x, int32_t y, int32_t w, int32_t h, uint32_t top_argb, uint32_t bottom_argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || w <= 0 || h <= 0) return;
    glBegin(GL_QUADS);
    nn_gl_color(top_argb);
    glVertex2i(x, y);
    glVertex2i(x + w, y);
    nn_gl_color(bottom_argb);
    glVertex2i(x + w, y + h);
    glVertex2i(x, y + h);
    glEnd();
}

void nn_gpu_draw_rect(void* win, int32_t x, int32_t y, int32_t w, int32_t h, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || w <= 0 || h <= 0) return;
    nn_gl_color(argb);
    glBegin(GL_LINE_LOOP);
    glVertex2f((float)x + 0.5f, (float)y + 0.5f);
    glVertex2f((float)(x + w) - 0.5f, (float)y + 0.5f);
    glVertex2f((float)(x + w) - 0.5f, (float)(y + h) - 0.5f);
    glVertex2f((float)x + 0.5f, (float)(y + h) - 0.5f);
    glEnd();
}

void nn_gpu_fill_rounded_rect(void* win, int32_t x, int32_t y, int32_t w, int32_t h, int32_t r, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || w <= 0 || h <= 0) return;
    if (r <= 0) {
        nn_gpu_fill_rect(win, x, y, w, h, argb);
        return;
    }
    int32_t maxR = (w < h ? w : h) / 2;
    if (r > maxR) r = maxR;

    nn_gl_color(argb);
    // Center and side rects
    glBegin(GL_QUADS);
    glVertex2i(x + r, y);
    glVertex2i(x + w - r, y);
    glVertex2i(x + w - r, y + h);
    glVertex2i(x + r, y + h);

    glVertex2i(x, y + r);
    glVertex2i(x + r, y + r);
    glVertex2i(x + r, y + h - r);
    glVertex2i(x, y + h - r);

    glVertex2i(x + w - r, y + r);
    glVertex2i(x + w, y + r);
    glVertex2i(x + w, y + h - r);
    glVertex2i(x + w - r, y + h - r);
    glEnd();

    // 4 rounded corners
    const int segs = 12;
    const float pi_half = 1.57079632679f;
    float cx[4] = { (float)(x + r), (float)(x + w - r), (float)(x + w - r), (float)(x + r) };
    float cy[4] = { (float)(y + r), (float)(y + r), (float)(y + h - r), (float)(y + h - r) };
    float start_ang[4] = { pi_half * 2.0f, pi_half * 3.0f, 0.0f, pi_half };
    for (int c = 0; c < 4; c++) {
        glBegin(GL_TRIANGLE_FAN);
        glVertex2f(cx[c], cy[c]);
        for (int i = 0; i <= segs; i++) {
            float a = start_ang[c] + pi_half * ((float)i / (float)segs);
            glVertex2f(cx[c] + cosf(a) * (float)r, cy[c] + sinf(a) * (float)r);
        }
        glEnd();
    }
}

void nn_gpu_draw_line(void* win, int32_t x0, int32_t y0, int32_t x1, int32_t y1, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled) return;
    nn_gl_color(argb);
    glBegin(GL_LINES);
    glVertex2f((float)x0 + 0.5f, (float)y0 + 0.5f);
    glVertex2f((float)x1 + 0.5f, (float)y1 + 0.5f);
    glEnd();
}

void nn_gpu_fill_circle(void* win, int32_t cx, int32_t cy, int32_t r, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || r <= 0) return;
    int segs = r < 16 ? 20 : (r > 64 ? 64 : r);
    nn_gl_color(argb);
    glBegin(GL_TRIANGLE_FAN);
    glVertex2f((float)cx, (float)cy);
    for (int i = 0; i <= segs; i++) {
        float a = 6.28318530718f * ((float)i / (float)segs);
        glVertex2f((float)cx + cosf(a) * (float)r, (float)cy + sinf(a) * (float)r);
    }
    glEnd();
}

void nn_gpu_draw_circle(void* win, int32_t cx, int32_t cy, int32_t r, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled || r <= 0) return;
    int segs = r < 16 ? 20 : (r > 64 ? 64 : r);
    nn_gl_color(argb);
    glBegin(GL_LINE_LOOP);
    for (int i = 0; i < segs; i++) {
        float a = 6.28318530718f * ((float)i / (float)segs);
        glVertex2f((float)cx + cosf(a) * (float)r, (float)cy + sinf(a) * (float)r);
    }
    glEnd();
}

void nn_gpu_fill_triangle(void* win, int32_t x0, int32_t y0, int32_t x1, int32_t y1, int32_t x2, int32_t y2, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled) return;
    nn_gl_color(argb);
    glBegin(GL_TRIANGLES);
    glVertex2i(x0, y0);
    glVertex2i(x1, y1);
    glVertex2i(x2, y2);
    glEnd();
}

void nn_gpu_draw_triangle(void* win, int32_t x0, int32_t y0, int32_t x1, int32_t y1, int32_t x2, int32_t y2, uint32_t argb) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled) return;
    nn_gl_color(argb);
    glBegin(GL_LINE_LOOP);
    glVertex2f((float)x0 + 0.5f, (float)y0 + 0.5f);
    glVertex2f((float)x1 + 0.5f, (float)y1 + 0.5f);
    glVertex2f((float)x2 + 0.5f, (float)y2 + 0.5f);
    glEnd();
}

void nn_gpu_draw_glyph(void* win, int32_t x, int32_t y, uint64_t glyph, uint32_t argb, int32_t scale) {
    NNWinState* st = (NNWinState*)win;
    if (!st || !st->gpu_enabled) return;
    if (scale < 1) scale = 1;
    nn_gl_color(argb);
    glBegin(GL_QUADS);
    for (int32_t row = 0; row < 8; row++) {
        uint64_t bits = (glyph >> ((7 - row) * 8)) & 0xFF;
        if (bits == 0) continue;
        for (int32_t col = 0; col < 8; col++) {
            if ((bits >> (7 - col)) & 1) {
                int32_t px = x + col * scale;
                int32_t py = y + row * scale;
                glVertex2i(px, py);
                glVertex2i(px + scale, py);
                glVertex2i(px + scale, py + scale);
                glVertex2i(px, py + scale);
            }
        }
    }
    glEnd();
}
