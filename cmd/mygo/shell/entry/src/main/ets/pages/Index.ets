import native from 'libentry.so';
import { display, promptAction, window } from '@kit.ArkUI';
import { pasteboard, BusinessError } from '@kit.BasicServicesKit';
import { notificationManager } from '@kit.NotificationKit';
import { picker, fileShare, fileUri, fileIo } from '@kit.CoreFileKit';
import { preferences } from '@kit.ArkData';
import { common, Want, wantConstant } from '@kit.AbilityKit';
import { deviceInfo } from '@kit.BasicServicesKit';
import { windowIds } from './windows';
import { webCommand } from './webs';
import { webview } from '@kit.ArkWeb';
import { MyGoPage } from './MyGoPage';
import { webControllers } from './webs';
import { imeKeyForContent } from './imekeys';
import { persistFolderGrants } from '../grants';
import { ConfigurationConstant } from '@kit.AbilityKit';

class Empty {}

// The overlay field's text as the edits carried it: onChange sends only
// what onWillInsert/onWillDelete missed (an input method's candidate
// commit), so a plain keystroke never replaces the whole text twice.
let imeMirror: string = '';

class TextResult {
  text: string = '';
}

class Answer {
  response: number = 0;
  checked: boolean = false;
}

class NormalBody {
  title: string = '';
  text: string = '';
  additionalText: string = '';
}

class DeviceInfo {
  type: string = '';
}

class ScreenInfo {
  widthPx: number = 0;
  heightPx: number = 0;
  density: number = 1;
  refreshRate: number = 60;
}

class ThemeInfo {
  dark: boolean = false;
}

class Paths {
  paths: string[] = [];
}

function normalBody(title: string, text: string): notificationManager.NotificationBasicContent {
  const b = new NormalBody();
  b.title = title;
  b.text = text;
  return b;
}

function contentOf(title: string, text: string): notificationManager.NotificationContent {
  const c: notificationManager.NotificationContent = {
    notificationContentType: notificationManager.ContentType.NOTIFICATION_CONTENT_BASIC_TEXT,
    normal: normalBody(title, text),
  };
  return c;
}

// Extra MyGo windows are OS subwindows, each with its own page and
// XComponent, so the desktop manages them (title bar, moving, stacking).
let windowStageRef: window.WindowStage | undefined = undefined;
const subWindows: Map<number, window.Window> = new Map<number, window.Window>();
// The handlers of the subwindows' events, as a window that moves into the
// app's own one must leave without telling the app it closed.
const subWindowEvents: Map<number, (event: window.WindowEventType) => void> =
  new Map<number, (event: window.WindowEventType) => void>();
// The names of the subwindows, as the window properties have no title to
// read back when one moves into the app's own window.
const subTitles: Map<number, string> = new Map<number, string>();
// The MyGo window the app's own window shows: the first one at the start,
// then a subwindow that moved in as the first one closed, since a
// subwindow cannot outlive the ability's main window.
let mainHostedId = 0;

// createWebWindow shows the page of a window MyGo makes: the host puts an
// ArkUI Web component where a native UI window has its XComponent.
async function createWebWindow(id: number, title: string): Promise<void> {
  const stage = windowStageRef ?? AppStorage.get<window.WindowStage>('windowStage');
  if (stage === undefined) {
    return;
  }
  if (id === 0) {
    // The first window is the app's own page, which shows the page instead
    // of an XComponent when MyGo asks for one.
    const main = stage.getMainWindowSync();
    const density = display.getDefaultDisplaySync().densityPixels;
    await main.resize(480 * density, 720 * density);
    AppStorage.setOrCreate('webMode', true);
    return;
  }
  const sub = await stage.createSubWindow(`mygo${id}`);
  subWindows.set(id, sub);
  windowIds.push(id);
  console.info(`MYGOWEB create ${id}`);
  await sub.setUIContent('pages/WebWindow');
  const density = display.getDefaultDisplaySync().densityPixels;
  await sub.resize(480 * density, 720 * density);
  await sub.moveWindowTo((60 + id * 40) * density, (60 + id * 40) * density);
  await sub.showWindow();
  console.info(`MYGOWEB shown ${id}`);
  const onEvent = (event: window.WindowEventType): void => {
    if (event === window.WindowEventType.WINDOW_DESTROYED) {
      subWindows.delete(id);
      subWindowEvents.delete(id);
      native.windowClosed(id);
    }
  };
  sub.on('windowEvent', onEvent);
  subWindowEvents.set(id, onEvent);
}

// windowWithTitle makes a subwindow with a title bar when the device
// supports it, so the windows MyGo sizes and names show as the desktop's
// do; older devices answer with 801 and get a plain one.
async function windowWithTitle(stage: window.WindowStage, id: number, title: string): Promise<window.Window> {
  try {
    return await stage.createSubWindowWithOptions(`mygo${id}`, { title: title, decorEnabled: true });
  } catch (err) {
    console.warn(`MYGO decorated subwindow failed, plain one: ${JSON.stringify(err)}`);
    return await stage.createSubWindow(`mygo${id}`);
  }
}

async function createSubWindow(id: number, title: string, w: number, h: number): Promise<void> {
  const stage = windowStageRef ?? AppStorage.get<window.WindowStage>('windowStage');
  if (stage === undefined || subWindows.has(id)) {
    return;
  }
  const sub = await windowWithTitle(stage, id, title);
  subWindows.set(id, sub);
  subTitles.set(id, title);
  // The page learns which window it draws: every subwindow has a page of
  // its own, and the XComponent of each takes its own name.
  windowIds.push(id);
  await sub.setUIContent('pages/SubWindow');
  const density = display.getDefaultDisplaySync().densityPixels;
  await sub.resize(w * density, h * density);
  try {
    sub.setResizeByDragEnabled(true);
  } catch (err) {
    console.warn(`MYGO resize by drag failed: ${JSON.stringify(err)}`);
  }
  await sub.moveWindowTo((80 + id * 40) * density, (80 + id * 40) * density);
  await sub.showWindow();
  const onEvent = (event: window.WindowEventType): void => {
    if (event === window.WindowEventType.WINDOW_DESTROYED) {
      subWindows.delete(id);
      subWindowEvents.delete(id);
      native.windowClosed(id);
    }
  };
  sub.on('windowEvent', onEvent);
  subWindowEvents.set(id, onEvent);
}

// docsUri names a path in the user's own documents the way the file
// picker does, so the file manager understands it. getUriFromPath only
// speaks for the app's sandbox: asked about /storage/Users/... it answers
// with a URI inside this app, which no other app can open.
function docsUri(path: string): string {
  if (path.startsWith('file://')) {
    return path;
  }
  return 'file://docs' + path;
}

// parentDir is the folder holding a path; a folder is its own parent's
// child, so a path ending in '/' still names the folder itself.
function parentDir(path: string): string {
  const trimmed = path.endsWith('/') ? path.slice(0, path.length - 1) : path;
  const cut = trimmed.lastIndexOf('/');
  return cut <= 0 ? '/' : trimmed.slice(0, cut);
}

// showInFolder opens the file manager on the folder holding a path, the
// way a desktop's "Show in Folder" does. HarmonyOS has no API that
// highlights an item, so this starts the ability that views a folder.
// The system matches such a want in more than one shape, so each is tried
// and logged: on a device that refuses them all, the picker opens on the
// folder instead, which still puts the user in the right place.
async function showInFolder(ctx: common.UIAbilityContext, path: string): Promise<void> {
  // A file is shown by the folder holding it; a folder opens as itself.
  let target = path;
  try {
    if (!fileIo.statSync(path).isDirectory()) {
      target = parentDir(path);
    }
  } catch (err) {
    console.warn(`MYGOSHELL showInFolder stat failed for ${path}: ${JSON.stringify(err)}`);
    target = parentDir(path);
  }
  const uri = docsUri(target);
  const flags = wantConstant.Flags.FLAG_AUTH_READ_URI_PERMISSION |
    wantConstant.Flags.FLAG_AUTH_WRITE_URI_PERMISSION;
  const tries: Want[] = [
    { action: 'ohos.want.action.viewData', uri: uri, type: 'general.folder', flags: flags },
    { action: 'ohos.want.action.viewData', uri: uri, flags: flags },
    { action: 'ohos.want.action.viewData', uri: uri, type: 'general.folder',
      bundleName: 'com.huawei.hmos.files', flags: flags },
  ];
  for (let i = 0; i < tries.length; i++) {
    const w = tries[i];
    try {
      await ctx.startAbility(w);
      console.info(`MYGOSHELL showInFolder ok try=${i} uri=${uri}`);
      return;
    } catch (err) {
      console.warn(`MYGOSHELL showInFolder try=${i} failed: ${JSON.stringify(err)}`);
    }
  }
  // Nothing views the folder on this device: the picker opens on it
  // instead, which still puts the user where the item is.
  console.warn(`MYGOSHELL showInFolder falling back to the picker for ${uri}`);
  const opts = new picker.DocumentSelectOptions();
  opts.defaultFilePathUri = uri;
  opts.selectMode = picker.DocumentSelectMode.FILE;
  opts.maxSelectNumber = 1;
  const view = new picker.DocumentViewPicker(ctx);
  try {
    const uris = await view.select(opts);
    console.info(`MYGOSHELL showInFolder picker answered ${uris.length} uri(s)`);
  } catch (err) {
    console.error(`MYGOSHELL showInFolder picker failed: ${JSON.stringify(err)}`);
  }
}

// removePath deletes a file, symlink or directory tree. The persisted
// READ|WRITE folder grant does not allow unlinking an item in a directory
// the app's uid cannot write to (e.g. a file_manager-owned 2771 folder);
// on API 20+ that needs a temporary DELETE_MODE grant on the target.
// Try plain fileIo first, then ask the file manager for authMode
// authorization on the parent folder and retry, so the user confirms the
// delete permission once per session instead of every discard.
async function removePath(ctx: common.UIAbilityContext, path: string): Promise<void> {
  const denied = (err: Object): boolean => {
    const e = err as BusinessError;
    return e.code === 13900001 || e.code === 13900012 ||
      JSON.stringify(err).indexOf('Permission denied') >= 0;
  };
  const removeTree = (p: string): void => {
    const st = fileIo.lstatSync(p);
    if (st.isSymbolicLink()) {
      fileIo.unlinkSync(p);
      return;
    }
    if (st.isDirectory()) {
      const names = fileIo.listFileSync(p, { recursion: false });
      for (let i = 0; i < names.length; i++) {
        removeTree(p + '/' + names[i]);
      }
      fileIo.rmdirSync(p);
      return;
    }
    fileIo.unlinkSync(p);
  };
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      removeTree(path);
      console.info(`MYGOSHELL removePath ok attempt=${attempt} ${path}`);
      return;
    } catch (err) {
      console.warn(`MYGOSHELL removePath failed attempt=${attempt} ${path}: ${JSON.stringify(err)}`);
      if (attempt === 1 || !denied(err)) {
        throw err as Error;
      }
      const opts = new picker.DocumentSelectOptions();
      opts.authMode = true;
      opts.selectMode = picker.DocumentSelectMode.FOLDER;
      opts.defaultFilePathUri = docsUri(parentDir(path));
      const view = new picker.DocumentViewPicker(ctx);
      try {
        const uris = await view.select(opts);
        console.info(`MYGOSHELL removePath authMode answered ${uris.length} uri(s)`);
      } catch (authErr) {
        console.error(`MYGOSHELL removePath authMode failed: ${JSON.stringify(authErr)}`);
        throw err as Error;
      }
    }
  }
}

async function handleHost(ctx: common.UIAbilityContext, op: string, args: Record<string, Object>): Promise<Object> {
  if (op === 'clipboard.write') {
    const data = pasteboard.createData(pasteboard.MIMETYPE_TEXT_PLAIN, args.text as string);
    await pasteboard.getSystemPasteboard().setData(data);
    return new Empty();
  }
  if (op === 'clipboard.read') {
    const data = await pasteboard.getSystemPasteboard().getData();
    const r = new TextResult();
    r.text = data.getPrimaryText();
    return r;
  }
  if (op === 'dialog.message') {
    const labels = (args.buttons ?? []) as string[];
    const buttons: promptAction.Button[] = [];
    for (let i = 0; i < labels.length; i++) {
      const b: promptAction.Button = { text: labels[i], color: '#1862fa' };
      buttons.push(b);
    }
    if (buttons.length === 0) {
      const ok: promptAction.Button = { text: 'OK', color: '#1862fa' };
      buttons.push(ok);
    }
    const res = await promptAction.showDialog({
      title: args.title as string,
      message: args.message as string,
      buttons: buttons,
    });
    const a = new Answer();
    a.response = res.index ?? 0;
    return a;
  }
  if (op === 'dialog.open') {
    const opts = new picker.DocumentSelectOptions();
    if (args.dir as boolean) {
      // Folder mode: only 2-in-1 devices support it, and only one folder at a time.
      opts.selectMode = picker.DocumentSelectMode.FOLDER;
      opts.maxSelectNumber = 1;
    } else {
      opts.maxSelectNumber = (args.multiple as boolean) ? 8 : 1;
    }
    const view = new picker.DocumentViewPicker(ctx);
    const uris = await view.select(opts);
    if (args.dir as boolean) {
      // The picker grants a temporary permission that dies with this
      // run; persist it, so Recent opens the folder without picking
      // the same folder again after a restart.
      await persistFolderGrants(ctx, uris);
    }
    // Picker answers with file://docs/<abs path> URIs; turn them into the
    // plain filesystem paths the app reads.
    const paths = uris.map((u: string) =>
      u.startsWith('file://docs') ? u.slice('file://docs'.length) : u.replace('file://', ''));
    const r = new Paths();
    r.paths = paths;
    return r;
  }
  if (op === 'dialog.save') {
    const opts = new picker.DocumentSaveOptions();
    opts.newFileNames = [args.name as string];
    const view = new picker.DocumentViewPicker(ctx);
    const uris = await view.save(opts);
    const r = new Paths();
    r.paths = uris;
    return r;
  }
  if (op === 'app.exit') {
    // The Go runtime's loop ended: the app has nothing left to show, so
    // the ability ends too.
    try {
      await ctx.terminateSelf();
    } catch (err) {
      console.error(`MYGO app exit failed: ${JSON.stringify(err)}`);
    }
    return new Empty();
  }
  if (op === 'window.close') {
    const id = args.id as number;
    if (id === 0 || id === mainHostedId) {
      // The window the app's own window shows: a subwindow cannot outlive
      // the ability's main window, so when MyGo closes it while other
      // windows are open, the newest of those moves into it instead; with
      // none left, the ability ends, as nothing is on the screen.
      const stage = windowStageRef ?? AppStorage.get<window.WindowStage>('windowStage');
      const main = stage?.getMainWindowSync();
      const ids: number[] = [];
      subWindows.forEach((_w: window.Window, k: number): void => {
        ids.push(k);
      });
      if (main !== undefined && ids.length > 0) {
        const top = ids[ids.length - 1];
        const sub = subWindows.get(top) as window.Window;
        const title = subTitles.get(top) ?? '';
        const handler = subWindowEvents.get(top);
        if (handler !== undefined) {
          try {
            sub.off('windowEvent', handler);
          } catch (err) {
            console.warn(`MYGO promoted off failed: ${JSON.stringify(err)}`);
          }
        }
        subWindows.delete(top);
        subWindowEvents.delete(top);
        subTitles.delete(top);
        try {
          await sub.destroyWindow();
        } catch (err) {
          console.warn(`MYGO promoted destroy failed: ${JSON.stringify(err)}`);
        }
        // The window lives on in the app's own one: its page takes the
        // window's XComponent, which the Go runtime binds as it made it.
        mainHostedId = top;
        windowIds.push(top);
        try {
          await main.setUIContent('pages/SubWindow');
        } catch (err) {
          console.error(`MYGO promote page failed: ${JSON.stringify(err)}`);
        }
        if (title !== '') {
          try {
            await main.setWindowTitle(title);
          } catch (err) {
            console.warn(`MYGO promoted set title failed: ${JSON.stringify(err)}`);
          }
        }
        return new Empty();
      }
      try {
        await ctx.terminateSelf();
      } catch (err) {
        console.warn(`MYGO terminate failed: ${JSON.stringify(err)}`);
      }
      return new Empty();
    }
    const sub = subWindows.get(id);
    if (sub !== undefined) {
      subWindows.delete(id);
      subWindowEvents.delete(id);
      subTitles.delete(id);
      await sub.destroyWindow();
    }
    return new Empty();
  }
  if (op === 'web.create') {
    await createWebWindow(args.id as number, (args.title ?? '') as string);
    return new Empty();
  }
  if (op.startsWith('web.')) {
    webCommand(args.id as number, op, args);
    return new Empty();
  }
  if (op === 'window.create') {
    const w = (args.w as number) || 360;
    const h = (args.h as number) || 300;
    await createSubWindow(args.id as number, (args.title ?? '') as string, w, h);
    return new Empty();
  }
  if (op === 'window.update') {
    // Later titles and sizes of a window MyGo made: its name on the title
    // bar, and the size the app asks for. The window the app's own one
    // shows (the first, or a subwindow that moved in) answers as itself.
    const id = args.id as number;
    const density = display.getDefaultDisplaySync().densityPixels;
    const stage = windowStageRef ?? AppStorage.get<window.WindowStage>('windowStage');
    const win = (id === 0 || id === mainHostedId)
      ? stage?.getMainWindowSync()
      : subWindows.get(id);
    if (win !== undefined) {
      if (typeof args.title === 'string') {
        try {
          await win.setWindowTitle(args.title as string);
          if (id !== 0) {
            subTitles.set(id, args.title as string);
          }
        } catch (err) {
          console.warn(`MYGO set title failed: ${JSON.stringify(err)}`);
        }
      }
      if (typeof args.w === 'number' && typeof args.h === 'number') {
        try {
          await win.resize((args.w as number) * density, (args.h as number) * density);
        } catch (err) {
          console.warn(`MYGO resize window failed: ${JSON.stringify(err)}`);
        }
      }
    }
    return new Empty();
  }
  if (op === 'notification.show') {
    await notificationManager.requestEnableNotification();
    const request: notificationManager.NotificationRequest = {
      id: 1,
      content: contentOf(args.title as string, args.body as string),
    };
    await notificationManager.publish(request);
    return new Empty();
  }
  if (op === 'notification.remove' || op === 'notification.clear') {
    await notificationManager.cancelAll();
    return new Empty();
  }
  if (op === 'shell.open') {
    const uri = args.uri as string;
    try {
      await ctx.startAbility({ action: 'ohos.want.action.viewData', uri: uri });
      console.info(`MYGOSHELL open ok ${uri}`);
    } catch (err) {
      console.error(`MYGOSHELL open failed for ${uri}: ${JSON.stringify(err)}`);
      throw err as Error;
    }
    return new Empty();
  }
  if (op === 'shell.openPath') {
    // A path, not a link: the app that views this kind of file opens it.
    // A folder has no viewer of its own, so it is shown as an item is.
    const path = args.path as string;
    let isDir = false;
    try {
      isDir = fileIo.statSync(path).isDirectory();
    } catch (err) {
      console.warn(`MYGOSHELL openPath stat failed for ${path}: ${JSON.stringify(err)}`);
    }
    if (isDir) {
      await showInFolder(ctx, path);
      return new Empty();
    }
    let uri = docsUri(path);
    try {
      uri = fileUri.getUriFromPath(path);
    } catch (err) {
      console.warn(`MYGOSHELL openPath sandbox uri failed for ${path}: ${JSON.stringify(err)}`);
    }
    try {
      await ctx.startAbility({
        action: 'ohos.want.action.viewData',
        uri: uri,
        flags: wantConstant.Flags.FLAG_AUTH_READ_URI_PERMISSION,
      });
      console.info(`MYGOSHELL openPath ok ${uri}`);
    } catch (err) {
      console.error(`MYGOSHELL openPath failed for ${uri}: ${JSON.stringify(err)}`);
      throw err as Error;
    }
    return new Empty();
  }
  if (op === 'shell.showInFolder') {
    await showInFolder(ctx, args.path as string);
    return new Empty();
  }
  if (op === 'shell.removePath') {
    await removePath(ctx, args.path as string);
    return new Empty();
  }
  if (op === 'device.info') {
    const d = new DeviceInfo();
    d.type = deviceInfo.deviceType;
    return d;
  }
  if (op === 'screen.info') {
    const d = display.getDefaultDisplaySync();
    const s = new ScreenInfo();
    s.widthPx = d.width;
    s.heightPx = d.height;
    s.density = d.densityPixels;
    s.refreshRate = d.refreshRate;
    return s;
  }
  if (op === 'theme.info') {
    const t = new ThemeInfo();
    t.dark = ctx.config.colorMode === ConfigurationConstant.ColorMode.COLOR_MODE_DARK;
    return t;
  }
  throw new Error(`unknown host call ${op}`);
}

@Entry
@Component
struct Index {
  @StorageLink('webMode') webMode: boolean = false;
  // The keyboard's state, as the Go runtime tells it: every page of a
  // window shows the overlay that types into it, and only the one whose
  // window the state belongs to does.
  @StorageLink('imeOn') imeOn: boolean = false;
  @StorageLink('imeText') @Watch('onImeText') imeText: string = '';
  @StorageLink('imeX') imeX: number = 0;
  @StorageLink('imeY') imeY: number = 0;
  @StorageLink('imeW') imeW: number = 1;
  @StorageLink('imeH') imeH: number = 1;
  @StorageLink('imeWin') imeWin: number = 0;

  onImeText(): void {
    imeMirror = this.imeText;
  }

  aboutToAppear(): void {
    console.info('MYGOBOOT index appears');
    try {
      this.start()
    } catch (e) {
      console.error(`MYGOBOOT failed: ${e}`);
    }
  }

  start(): void {
    windowStageRef = AppStorage.get<window.WindowStage>('windowStage');
    const d = display.getDefaultDisplaySync();
    native.setTextInputListener((json: string) => {
      const s = JSON.parse(json) as Record<string, Object>;
      const win = (s.win as number) ?? 0;
      AppStorage.setOrCreate('imeOn', s.on as boolean);
      AppStorage.setOrCreate('imeText', s.text as string);
      imeMirror = (s.text as string) ?? '';
      AppStorage.setOrCreate('imeX', s.x as number);
      AppStorage.setOrCreate('imeY', s.y as number);
      AppStorage.setOrCreate('imeW', Math.max(1, s.w as number));
      AppStorage.setOrCreate('imeH', Math.max(1, s.h as number));
      AppStorage.setOrCreate('imeWin', win);
    });
    native.setHostCallListener((json: string) => {
      const req = JSON.parse(json) as Record<string, Object>;
      const id = req.id as number;
      handleHost(getContext(this) as common.UIAbilityContext, req.op as string, (req.args ?? {}) as Record<string, Object>)
        .then((result: Object): void => {
          native.hostReply(JSON.stringify({ id: id, result: result }));
        })
        .catch((e: Error): void => {
          native.hostReply(JSON.stringify({ id: id, error: String(e) }));
        });
    });
    // The app's frontend is served at mygo://localhost/, a scheme of its
    // own: the Web components must know it before they are made.
    try {
      webview.WebviewController.customizeSchemes([
        { schemeName: 'mygo', isSupportCORS: true, isSupportFetch: true },
      ]);
    } catch (e) {
      console.error(`MYGO schemes: ${e}`);
    }
    try {
      native.start(getContext(this).filesDir, d.densityPixels);
    } catch (e) {
      console.error(`MYGO start failed: ${e}`);
    }
  }

  build() {
    Stack() {
      if (this.webMode) {
        MyGoPage({ windowId: 0 })
      } else {
      XComponent({ id: 'mygo', type: 'surface', libraryname: 'entry' })
        .width('100%')
        .height('100%')
        // The surface takes the keyboard's focus, or no key ever reaches
        // the native dispatch: ArkUI gives keys only to the focused node.
        .focusable(true)
        .defaultFocus(true)
        // focusOnTouch would re-focus the surface when the touch is
        // processed -- after the overlay already took the focus -- and
        // steal it back (the device log caught it 150ms later). The
        // surface takes the focus itself, and only while no overlay
        // holds the keyboard.
        .onTouch((e: TouchEvent) => {
          if (e.type === TouchType.Down && !(this.imeOn && this.imeWin === 0)) {
            focusControl.requestFocus('mygo');
          }
        })
        .onAreaChange((oldArea: Area, newArea: Area) => {
          const w = Number(newArea.width);
          const h = Number(newArea.height);
          // The window's own density: the display's may differ, and the
          // surface must be as many pixels as the window has.
          const rect = windowStageRef?.getMainWindowSync().getWindowProperties().windowRect;
          let density = 0;
          if (rect !== undefined && rect.width > 0) {
            density = rect.width / w;
          }
          native.resize(w, h, density);
        })
        .onAxisEvent((event: AxisEvent) => {
          if (event.action === AxisAction.UPDATE) {
            native.scrollId(0, event.getHorizontalAxisValue(), event.getVerticalAxisValue(), event.x, event.y);
          }
        })
      if (this.imeOn && this.imeWin === 0) {
        // The invisible field takes the keyboard as it appears: without
        // the focus no input method binds to it and no character comes.
        // onWillInsert/onWillDelete carry each edit as it happens (the
        // caret stays where the content put it); onChange is the net for
        // what those miss (a candidate commit), as a whole-text replace.
        TextInput({ text: this.imeText })
          .id('mygoIme0')
          .position({ x: this.imeX, y: this.imeY })
          .width(Math.max(this.imeW, 24))
          .height(Math.max(this.imeH, 24))
          .opacity(0.02)
          .caretColor(Color.Transparent)
          .defaultFocus(true)
          .enableKeyboardOnFocus(true)
          .onAppear(() => {
            // defaultFocus only fires at the page's first build; this
            // field mounts later, when the content asks for the keyboard,
            // and ArkUI leaves the focus on the surface. Take it once,
            // here, so the input method binds its session to the field.
            console.info('MYGOIME appear overlay0');
            focusControl.requestFocus('mygoIme0');
          })
          .onFocus(() => {
            console.info('MYGOIME focus overlay0');
          })
          .onWillInsert((v: InsertValue): boolean => {
            console.info(`MYGOIME insert0 off=${v.insertOffset} len=${v.insertValue.length}`);
            imeMirror = imeMirror.slice(0, v.insertOffset) + v.insertValue + imeMirror.slice(v.insertOffset);
            native.textInputEvent(JSON.stringify({
              text: v.insertValue, composing: false,
              from: v.insertOffset, to: v.insertOffset, win: 0
            }));
            return true;
          })
          .onWillDelete((v: DeleteValue): boolean => {
            const n = v.deleteValue.length;
            const from = v.direction === TextDeleteDirection.BACKWARD ? v.deleteOffset - n : v.deleteOffset;
            imeMirror = imeMirror.slice(0, from) + imeMirror.slice(from + n);
            native.textInputEvent(JSON.stringify({
              text: '', composing: false, from: from, to: from + n, win: 0
            }));
            return true;
          })
          .onChange((v: string) => {
            // The edits onWillInsert/onWillDelete carried already match
            // the field: only what they missed (a candidate commit) is
            // sent, as the whole text replacing the field's own.
            console.info(`MYGOIME change0 len=${v.length} mirror=${imeMirror.length}`);
            if (v !== imeMirror) {
              native.textInputEvent(JSON.stringify({ text: v, composing: false, from: 0, to: 0, win: 0, full: true }));
            }
            imeMirror = v;
          })
          .onKeyEvent((e: KeyEvent) => {
            if (imeKeyForContent(e, 0)) {
              e.stopPropagation();
            }
          })
          .onBlur(() => {
            // The focus went where the user pointed (the surface, or
            // another window): let it stay there. The overlay takes the
            // keyboard again when it next appears (defaultFocus), and
            // the surface's own keys keep working meanwhile.
            console.info('MYGOIME blur overlay0');
          })
      }
      }
    }
    .width('100%')
    .height('100%')
  }
}
