// MyGo's host on HarmonyOS: an ArkTS page makes an XComponent, this module
// takes its OHNativeWindow and input events, and hands them to the Go
// runtime MyGo runs in. Calls the other way (clipboard, dialogs, the
// keyboard) go through a threadsafe function to ArkTS.
#include "napi/native_api.h"
#include "ace/xcomponent/native_interface_xcomponent.h"
#include <hilog/log.h>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <vector>
#include "native_buffer/buffer_common.h"
#include "native_window/external_window.h"

#define LOGI(...) OH_LOG_Print(LOG_APP, LOG_INFO, 0xD002, "MYGO", __VA_ARGS__)

// ---- the Go side (libapp.a) ----
extern "C" {
void mygo_start(char *filesDir);
void mygo_surface_created(uintptr_t native, double width, double height, double scale);
void mygo_surface_created_id(unsigned long long id, uintptr_t native, double width, double height, double scale);
void mygo_surface_resized(double width, double height, double scale);
void mygo_surface_resized_id(unsigned long long id, double width, double height, double scale);
void mygo_surface_destroyed();
void mygo_surface_shown(int shown);
void mygo_surface_shown_id(unsigned long long id, int shown);
void mygo_touch(int phase, int id, double x, double y, double pressure);
void mygo_touch_id(unsigned long long win, int phase, int id, double x, double y, double pressure);
void mygo_mouse(int phase, double x, double y, int button);
void mygo_mouse_id(unsigned long long win, int phase, double x, double y, int button);
void mygo_key(int down, int code, char *text);
void mygo_key_id(unsigned long long win, int down, int code, char *text);
void mygo_focus_id(unsigned long long win, int focused);
void mygo_scroll(double dx, double dy);
void mygo_scroll_at(double dx, double dy, double x, double y);
void mygo_scroll_id(unsigned long long win, double dx, double dy, double x, double y);
void mygo_resize_id(int id, double width, double height, double scale);
void mygo_frame();
void mygo_quit();
void mygo_text_input(char *json);
void mygo_host_reply(char *json);
void mygo_window_closed(int id);
void mygo_web_ready(int id);
void mygo_web_nav(int id, int kind, char *text, int code);
void mygo_web_history(int id, int canBack, int canFwd);
void mygo_web_message(int id, char *json);
void mygo_web_async_result(int id, char *result);
char *mygo_web_scheme(int id, char *url, char *method, char *header, char *body);
void mygo_free(char *p);
void mygo_web_close_request(int id);
}

static double g_density = 1.0;

// Logs what the Go runtime writes to its standard output and error.
extern "C" void mygo_log(int level, char *line, int len) {
    OH_LOG_Print(LOG_APP, level == 0 ? LOG_INFO : LOG_ERROR, 0xD002, "MYGO", "%{public}s", line);
}

// ---- XComponent events ----

static unsigned long long ComponentID(OH_NativeXComponent *component) {
    char buf[64] = {0};
    uint64_t size = sizeof(buf) - 1;
    if (OH_NativeXComponent_GetXComponentId(component, buf, &size) != 0) {
        return 0;
    }
    unsigned long long id = 0;
    for (uint64_t i = 0; i < size; i++) {
        if (buf[i] >= '0' && buf[i] <= '9') {
            id = id * 10 + (unsigned long long)(buf[i] - '0');
        }
    }
    return id;
}

static void OnSurfaceCreatedCB(OH_NativeXComponent *component, void *window) {
    uint64_t w = 0, h = 0;
    OH_NativeXComponent_GetXComponentSize(component, window, &w, &h);
    OH_NativeWindow_SetColorSpace(static_cast<OHNativeWindow *>(window), OH_COLORSPACE_BT709_FULL);
    OH_NativeBuffer_ColorSpace cs = OH_COLORSPACE_NONE;
    OH_NativeWindow_GetColorSpace(static_cast<OHNativeWindow *>(window), &cs);
    LOGI("surface colorspace=%{public}d", (int)cs);
    LOGI("surface created size=%{public}llux%{public}llu density=%{public}f",
         (unsigned long long)w, (unsigned long long)h, g_density);
    mygo_surface_created_id(ComponentID(component), reinterpret_cast<uintptr_t>(window), (double)w, (double)h, g_density);
}

static void OnSurfaceChangedCB(OH_NativeXComponent *component, void *window) {
    uint64_t w = 0, h = 0;
    OH_NativeXComponent_GetXComponentSize(component, window, &w, &h);
    LOGI("surface changed size=%{public}llux%{public}llu", (unsigned long long)w, (unsigned long long)h);
    mygo_surface_resized_id(ComponentID(component), (double)w, (double)h, g_density);
}

static void OnSurfaceDestroyedCB(OH_NativeXComponent *component, void *window) {
    LOGI("surface destroyed");
    mygo_surface_destroyed();
}

static void OnSurfaceShowCB(OH_NativeXComponent *component, void *window) {
    mygo_surface_shown_id(ComponentID(component), 1);
}

static void OnSurfaceHideCB(OH_NativeXComponent *component, void *window) {
    mygo_surface_shown_id(ComponentID(component), 0);
}

static void OnFrameCB(OH_NativeXComponent *component, uint64_t timestamp, uint64_t targetTimestamp) {
    mygo_frame();
}

// Touch and mouse input comes from the component's own dispatch: the
// host's ArkTS events on the surface never came on the device, so the
// pages take none of these. The dispatch tells no mouse from a finger,
// which the mouse's own callback answers apart, and the log of every
// event says what came, for the drags that puzzle.
static void DispatchTouchEventCB(OH_NativeXComponent *component, void *window) {
    OH_NativeXComponent_TouchEvent event;
    if (OH_NativeXComponent_GetTouchEvent(component, window, &event) != 0 || event.numPoints == 0) {
        return;
    }
    int phase = 1;
    switch (event.type) {
        case OH_NATIVEXCOMPONENT_DOWN: phase = 0; break;
        case OH_NATIVEXCOMPONENT_UP: phase = 2; break;
        case OH_NATIVEXCOMPONENT_CANCEL: phase = 3; break;
        default: phase = 1; break;
    }
    LOGI("touch id=%{public}llu p%{public}d f%{public}d %{public}.1f,%{public}.1f n%{public}d",
         ComponentID(component), phase, (int)event.touchPoints[0].id,
         event.touchPoints[0].x / g_density, event.touchPoints[0].y / g_density,
         (int)event.numPoints);
    mygo_touch_id(ComponentID(component), phase, (int)event.touchPoints[0].id,
                  event.touchPoints[0].x / g_density, event.touchPoints[0].y / g_density, 0.0);
}

static void DispatchHoverEventCB(OH_NativeXComponent *component, bool isHover) {
    LOGI("hover id=%{public}llu %{public}d", (long long)ComponentID(component), isHover ? 1 : 0);
}

static void DispatchMouseEventCB(OH_NativeXComponent *component, void *window) {
    OH_NativeXComponent_MouseEvent ev;
    if (OH_NativeXComponent_GetMouseEvent(component, window, &ev) != 0) {
        return;
    }
    int phase = 1;
    switch (ev.action) {
        case OH_NATIVEXCOMPONENT_MOUSE_PRESS: phase = 0; break;
        case OH_NATIVEXCOMPONENT_MOUSE_RELEASE: phase = 2; break;
        case OH_NATIVEXCOMPONENT_MOUSE_CANCEL: phase = 3; break;
        default: phase = 1; break;
    }
    int button = 0;
    if (ev.button == OH_NATIVEXCOMPONENT_RIGHT_BUTTON) {
        button = 1;
    } else if (ev.button == OH_NATIVEXCOMPONENT_MIDDLE_BUTTON) {
        button = 2;
    }
    LOGI("mouse id=%{public}llu a%{public}d b%{public}x p%{public}d %{public}.1f,%{public}.1f",
         (long long)ComponentID(component), (int)ev.action, (int)ev.button, phase,
         ev.x / g_density, ev.y / g_density);
    mygo_mouse_id(ComponentID(component), phase, ev.x / g_density, ev.y / g_density, button);
}

static void DispatchKeyEventCB(OH_NativeXComponent *component, void *window) {
    OH_NativeXComponent_KeyEvent *ev = nullptr;
    if (OH_NativeXComponent_GetKeyEvent(component, &ev) != 0 || ev == nullptr) {
        LOGI("key id=%{public}llu get failed", ComponentID(component));
        return;
    }
    OH_NativeXComponent_KeyAction action = OH_NATIVEXCOMPONENT_KEY_ACTION_UNKNOWN;
    OH_NativeXComponent_GetKeyEventAction(ev, &action);
    OH_NativeXComponent_KeyCode code = static_cast<OH_NativeXComponent_KeyCode>(0);
    OH_NativeXComponent_GetKeyEventCode(ev, &code);
    LOGI("key id=%{public}llu a%{public}d c%{public}d",
         ComponentID(component), (int)action, (int)code);
    mygo_key_id(ComponentID(component), action == OH_NATIVEXCOMPONENT_KEY_ACTION_UP ? 0 : 1, (int)code, nullptr);
}

// The XComponent gaining or losing the keyboard's focus: the content lets
// go of the keys held when it loses it, and the log says whether the
// surface ever takes the focus at all.
static void DispatchFocusEventCB(OH_NativeXComponent *component, void *window) {
    LOGI("focus id=%{public}llu on", ComponentID(component));
    mygo_focus_id(ComponentID(component), 1);
}

// The surface losing the focus is not the window losing the keyboard:
// the ime overlay of the same window takes it next, and the content must
// keep its edit session (a blur here would close the keyboard state and
// unmount the overlay mid-word). Only the modifier state lets go, as the
// releases land on whoever took the focus.
static void DispatchBlurEventCB(OH_NativeXComponent *component, void *window) {
    LOGI("focus id=%{public}llu off", ComponentID(component));
}

static OH_NativeXComponent_Callback g_callback = {
    .OnSurfaceCreated = OnSurfaceCreatedCB,
    .OnSurfaceChanged = OnSurfaceChangedCB,
    .OnSurfaceDestroyed = OnSurfaceDestroyedCB,
    .DispatchTouchEvent = DispatchTouchEventCB,
};

static OH_NativeXComponent_MouseEvent_Callback g_mouse = {
    .DispatchMouseEvent = DispatchMouseEventCB,
    .DispatchHoverEvent = DispatchHoverEventCB,
};

// ---- Go -> ArkTS ----

static napi_threadsafe_function g_textInput = nullptr;
static napi_threadsafe_function g_hostCall = nullptr;

extern "C" void mygo_host_textinput(char *json) {
    if (g_textInput == nullptr || json == nullptr) {
        return;
    }
    char *copy = strdup(json);
    if (copy == nullptr) {
        return;
    }
    if (napi_call_threadsafe_function(g_textInput, copy, napi_tsfn_nonblocking) != napi_ok) {
        free(copy);
    }
}

extern "C" void mygo_host_call(char *json) {
    if (g_hostCall == nullptr || json == nullptr) {
        return;
    }
    char *copy = strdup(json);
    if (copy == nullptr) {
        return;
    }
    if (napi_call_threadsafe_function(g_hostCall, copy, napi_tsfn_nonblocking) != napi_ok) {
        free(copy);
    }
}

static void CallJs(napi_env env, napi_value jsCb, void *context, void *data) {
    char *json = static_cast<char *>(data);
    if (env != nullptr && jsCb != nullptr) {
        napi_value arg;
        napi_create_string_utf8(env, json, NAPI_AUTO_LENGTH, &arg);
        napi_value undefined;
        napi_get_undefined(env, &undefined);
        napi_call_function(env, undefined, jsCb, 1, &arg, nullptr);
    }
    free(json);
}

static void MakeThreadsafe(napi_env env, napi_value cb, const char *name,
                           napi_threadsafe_function *out) {
    if (*out != nullptr) {
        napi_release_threadsafe_function(*out, napi_tsfn_release);
        *out = nullptr;
    }
    napi_value resource;
    napi_create_string_utf8(env, name, NAPI_AUTO_LENGTH, &resource);
    napi_create_threadsafe_function(env, cb, nullptr, resource, 0, 1, nullptr, nullptr, nullptr,
                                    CallJs, out);
}

// ---- NAPI ----

static napi_value Start(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    double density = 0;
    if (argc > 1) {
        napi_get_value_double(env, argv[1], &density);
    }
    if (density > 0) {
        g_density = density;
    }
    char filesDir[1024] = {0};
    size_t len = 0;
    if (argc > 0) {
        napi_get_value_string_utf8(env, argv[0], filesDir, sizeof(filesDir) - 1, &len);
    }
    LOGI("start density=%{public}f", g_density);
    mygo_start(filesDir);
    return nullptr;
}

// Resize takes the XComponent's size in vp and the density the vp are of:
// the host knows both, and its display's density may differ from the one
// that draws it.
static napi_value Resize(napi_env env, napi_callback_info info) {
    size_t argc = 3;
    napi_value argv[3];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    double wvp = 0, hvp = 0, density = 0;
    napi_get_value_double(env, argv[0], &wvp);
    napi_get_value_double(env, argv[1], &hvp);
    if (argc > 2) {
        napi_get_value_double(env, argv[2], &density);
    }
    if (density > 0) {
        g_density = density;
    }
    mygo_surface_resized(wvp * g_density, hvp * g_density, g_density);
    return nullptr;
}

static napi_value SetTextInputListener(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    MakeThreadsafe(env, argv[0], "mygoTextInput", &g_textInput);
    LOGI("text input listener set");
    return nullptr;
}

static napi_value TextInputEvent(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    // The whole text of a commit message may ride along: a truncation
    // would break the JSON and drop the edit silently.
    size_t len = 0;
    if (argc > 0) {
        napi_get_value_string_utf8(env, argv[0], nullptr, 0, &len);
    }
    if (len == 0 || len > 1024 * 1024) {
        return nullptr;
    }
    std::vector<char> buf(len + 1, 0);
    if (argc > 0) {
        napi_get_value_string_utf8(env, argv[0], buf.data(), buf.size(), &len);
    }
    mygo_text_input(buf.data());
    return nullptr;
}

// KeyId forwards a key the ime overlay caught (Escape, Tab, an edited
// shortcut) to the content, in the window's own id.
static napi_value KeyId(napi_env env, napi_callback_info info) {
    size_t argc = 3;
    napi_value argv[3];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t win = 0, down = 0, code = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &win); }
    if (argc > 1) { napi_get_value_int32(env, argv[1], &down); }
    if (argc > 2) { napi_get_value_int32(env, argv[2], &code); }
    mygo_key_id((unsigned long long)win, down, code, nullptr);
    return nullptr;
}

static napi_value SetHostCallListener(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    MakeThreadsafe(env, argv[0], "mygoHostCall", &g_hostCall);
    LOGI("host call listener set");
    return nullptr;
}

static napi_value ResizeId(napi_env env, napi_callback_info info) {
    size_t argc = 4;
    napi_value argv[4];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    double w = 0, h = 0, density = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    if (argc > 1) { napi_get_value_double(env, argv[1], &w); }
    if (argc > 2) { napi_get_value_double(env, argv[2], &h); }
    if (argc > 3) { napi_get_value_double(env, argv[3], &density); }
    mygo_resize_id(id, w, h, density);
    return nullptr;
}

static napi_value Scroll(napi_env env, napi_callback_info info) {
    size_t argc = 4;
    napi_value argv[4];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    double dx = 0, dy = 0, x = 0, y = 0;
    if (argc > 0) { napi_get_value_double(env, argv[0], &dx); }
    if (argc > 1) { napi_get_value_double(env, argv[1], &dy); }
    if (argc > 2) { napi_get_value_double(env, argv[2], &x); }
    if (argc > 3) { napi_get_value_double(env, argv[3], &y); }
    mygo_scroll_at(dx, dy, x, y);
    return nullptr;
}

// ScrollId is the wheel of a window beyond the first.
static napi_value ScrollId(napi_env env, napi_callback_info info) {
    size_t argc = 5;
    napi_value argv[5];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    double dx = 0, dy = 0, x = 0, y = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    if (argc > 1) { napi_get_value_double(env, argv[1], &dx); }
    if (argc > 2) { napi_get_value_double(env, argv[2], &dy); }
    if (argc > 3) { napi_get_value_double(env, argv[3], &x); }
    if (argc > 4) { napi_get_value_double(env, argv[4], &y); }
    mygo_scroll_id((unsigned long long)id, dx, dy, x, y);
    return nullptr;
}

// TouchId is a touch of the window id, which the host's pages send: their
// events say what a finger or a mouse laid on the window, in the window's
// own units. Phase 0 down, 1 move, 2 up, 3 cancel; id numbers the finger.
static napi_value TouchId(napi_env env, napi_callback_info info) {
    size_t argc = 6;
    napi_value argv[6];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t win = 0, phase = 1, finger = 0;
    double x = 0, y = 0, pressure = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &win); }
    if (argc > 1) { napi_get_value_int32(env, argv[1], &phase); }
    if (argc > 2) { napi_get_value_int32(env, argv[2], &finger); }
    if (argc > 3) { napi_get_value_double(env, argv[3], &x); }
    if (argc > 4) { napi_get_value_double(env, argv[4], &y); }
    if (argc > 5) { napi_get_value_double(env, argv[5], &pressure); }
    mygo_touch_id((unsigned long long)win, phase, finger, x, y, pressure);
    return nullptr;
}

// MouseId is a mouse event of the window id, which the host's pages send:
// phase 0 press, 1 move (a hover included), 2 release, 3 cancel, and the
// button 0 primary, 1 secondary, 2 middle.
static napi_value MouseId(napi_env env, napi_callback_info info) {
    size_t argc = 5;
    napi_value argv[5];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t win = 0, phase = 1, button = 0;
    double x = 0, y = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &win); }
    if (argc > 1) { napi_get_value_int32(env, argv[1], &phase); }
    if (argc > 2) { napi_get_value_double(env, argv[2], &x); }
    if (argc > 3) { napi_get_value_double(env, argv[3], &y); }
    if (argc > 4) { napi_get_value_int32(env, argv[4], &button); }
    mygo_mouse_id((unsigned long long)win, phase, x, y, button);
    return nullptr;
}

static napi_value WebReady(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    mygo_web_ready(id);
    return nullptr;
}

static napi_value WebNav(napi_env env, napi_callback_info info) {
    size_t argc = 4;
    napi_value argv[4];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0, kind = 0, code = 0;
    char text[2048] = {0};
    size_t len = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    if (argc > 1) { napi_get_value_int32(env, argv[1], &kind); }
    if (argc > 2) { napi_get_value_string_utf8(env, argv[2], text, sizeof(text) - 1, &len); }
    if (argc > 3) { napi_get_value_int32(env, argv[3], &code); }
    mygo_web_nav(id, kind, text, code);
    return nullptr;
}

static napi_value WebHistory(napi_env env, napi_callback_info info) {
    size_t argc = 3;
    napi_value argv[3];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0, back = 0, fwd = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    if (argc > 1) { napi_get_value_int32(env, argv[1], &back); }
    if (argc > 2) { napi_get_value_int32(env, argv[2], &fwd); }
    mygo_web_history(id, back, fwd);
    return nullptr;
}

static napi_value WebMessage(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    char buf[65536] = {0};
    size_t len = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    if (argc > 1) { napi_get_value_string_utf8(env, argv[1], buf, sizeof(buf) - 1, &len); }
    mygo_web_message(id, buf);
    return nullptr;
}

static napi_value WebAsyncResult(napi_env env, napi_callback_info info) {
    size_t argc = 2;
    napi_value argv[2];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    char buf[65536] = {0};
    size_t len = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    if (argc > 1) { napi_get_value_string_utf8(env, argv[1], buf, sizeof(buf) - 1, &len); }
    mygo_web_async_result(id, buf);
    return nullptr;
}

// WebScheme serves a request the host's Web component intercepted, which
// answers at once: it returns what Go served, as JSON.
static napi_value WebScheme(napi_env env, napi_callback_info info) {
    size_t argc = 5;
    napi_value argv[5];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    char url[8192] = {0}, method[32] = {0}, header[16384] = {0}, body[4096] = {0};
    size_t len = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    if (argc > 1) { napi_get_value_string_utf8(env, argv[1], url, sizeof(url) - 1, &len); }
    if (argc > 2) { napi_get_value_string_utf8(env, argv[2], method, sizeof(method) - 1, &len); }
    if (argc > 3) { napi_get_value_string_utf8(env, argv[3], header, sizeof(header) - 1, &len); }
    if (argc > 4) { napi_get_value_string_utf8(env, argv[4], body, sizeof(body) - 1, &len); }
    char *json = mygo_web_scheme(id, url, method, header, body);
    napi_value out;
    napi_create_string_utf8(env, json == nullptr ? "" : json, NAPI_AUTO_LENGTH, &out);
    mygo_free(json);
    return out;
}

static napi_value WebCloseRequest(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    mygo_web_close_request(id);
    return nullptr;
}

static napi_value WindowClosed(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    int32_t id = 0;
    if (argc > 0) { napi_get_value_int32(env, argv[0], &id); }
    mygo_window_closed(id);
    return nullptr;
}

static napi_value HostReply(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value argv[1];
    napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
    char buf[8192] = {0};
    size_t len = 0;
    if (argc > 0) {
        napi_get_value_string_utf8(env, argv[0], buf, sizeof(buf) - 1, &len);
    }
    mygo_host_reply(buf);
    return nullptr;
}

EXTERN_C_START
static napi_value Init(napi_env env, napi_value exports) {
    napi_value exportInstance = nullptr;
    if (napi_get_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &exportInstance) == napi_ok) {
        OH_NativeXComponent *component = nullptr;
        if (napi_unwrap(env, exportInstance, reinterpret_cast<void **>(&component)) == napi_ok && component) {
            LOGI("registering XComponent callbacks");
            OH_NativeXComponent_RegisterCallback(component, &g_callback);
            OH_NativeXComponent_RegisterMouseEventCallback(component, &g_mouse);
            OH_NativeXComponent_RegisterKeyEventCallback(component, DispatchKeyEventCB);
            OH_NativeXComponent_RegisterFocusEventCallback(component, DispatchFocusEventCB);
            OH_NativeXComponent_RegisterBlurEventCallback(component, DispatchBlurEventCB);
            OH_NativeXComponent_RegisterOnFrameCallback(component, OnFrameCB);
            OH_NativeXComponent_RegisterSurfaceShowCallback(component, OnSurfaceShowCB);
            OH_NativeXComponent_RegisterSurfaceHideCallback(component, OnSurfaceHideCB);
        }
    }

    napi_property_descriptor desc[] = {
        {"start", nullptr, Start, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"resize", nullptr, Resize, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"setTextInputListener", nullptr, SetTextInputListener, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"textInputEvent", nullptr, TextInputEvent, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"keyId", nullptr, KeyId, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"setHostCallListener", nullptr, SetHostCallListener, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"hostReply", nullptr, HostReply, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"windowClosed", nullptr, WindowClosed, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"scroll", nullptr, Scroll, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"scrollId", nullptr, ScrollId, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"touchId", nullptr, TouchId, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"mouseId", nullptr, MouseId, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"webReady", nullptr, WebReady, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"webNav", nullptr, WebNav, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"webHistory", nullptr, WebHistory, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"webMessage", nullptr, WebMessage, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"webAsyncResult", nullptr, WebAsyncResult, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"webScheme", nullptr, WebScheme, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"webCloseRequest", nullptr, WebCloseRequest, nullptr, nullptr, nullptr, napi_default, nullptr},
        {"resizeId", nullptr, ResizeId, nullptr, nullptr, nullptr, napi_default, nullptr},
    };
    napi_define_properties(env, exports, sizeof(desc) / sizeof(desc[0]), desc);
    return exports;
}
EXTERN_C_END

static napi_module g_module = {
    .nm_version = 1,
    .nm_flags = 0,
    .nm_filename = nullptr,
    .nm_register_func = Init,
    .nm_modname = "entry",
    .nm_priv = nullptr,
    .reserved = {0},
};

extern "C" __attribute__((constructor)) void RegisterEntryModule(void) {
    napi_module_register(&g_module);
}
