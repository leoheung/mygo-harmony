import native from 'libentry.so';
import { display } from '@kit.ArkUI';
import { windowIds } from './windows';
import { imeKeyForContent } from './imekeys';

// The overlay field's text as the edits carried it, as the main page's.
let subImeMirror: string = '';

// A MyGo window beyond the first: its own OS window, its own XComponent.
// MyGo draws into it exactly as it draws into the main one. The page also
// hosts the window that moved in as the first one closed, which the app's
// own window then shows.
@Entry
@Component
struct SubWindow {
  @State windowId: number = 1;
  @State density: number = 1;
  // The keyboard's state, as the Go runtime tells it: only the page whose
  // window the state belongs to shows the overlay that types into it.
  @StorageLink('imeOn') imeOn: boolean = false;
  @StorageLink('imeText') @Watch('onImeText') imeText: string = '';
  @StorageLink('imeX') imeX: number = 0;
  @StorageLink('imeY') imeY: number = 0;
  @StorageLink('imeW') imeW: number = 1;
  @StorageLink('imeH') imeH: number = 1;
  @StorageLink('imeWin') imeWin: number = 0;

  aboutToAppear(): void {
    this.density = display.getDefaultDisplaySync().densityPixels;
    const id = windowIds.shift();
    if (id !== undefined) {
      this.windowId = id;
    }
    subImeMirror = this.imeText;
  }

  onImeText(): void {
    subImeMirror = this.imeText;
  }

  build() {
    Stack() {
      XComponent({ id: `mygo${this.windowId}`, type: 'surface', libraryname: 'entry' })
        .width('100%')
        .height('100%')
        // The surface takes the keyboard's focus, or no key ever reaches
        // the native dispatch: ArkUI gives keys only to the focused node.
        .focusable(true)
        .defaultFocus(true)
        // As the main page: no focusOnTouch (it steals the overlay's
        // focus back); take it only while no overlay holds the keyboard.
        .onTouch((e: TouchEvent) => {
          if (e.type === TouchType.Down && !(this.imeOn && this.imeWin === this.windowId)) {
            focusControl.requestFocus(`mygo${this.windowId}`);
          }
        })
        .onAreaChange((oldArea: Area, newArea: Area) => {
          const w = Number(newArea.width);
          const h = Number(newArea.height);
          native.resizeId(this.windowId, w, h, this.density);
        })
        .onAxisEvent((event: AxisEvent) => {
          if (event.action === AxisAction.UPDATE) {
            native.scrollId(this.windowId, event.getHorizontalAxisValue(), event.getVerticalAxisValue(), event.x, event.y);
          }
        })
      if (this.imeOn && this.imeWin === this.windowId) {
        // As the main page's overlay: the field takes the keyboard as it
        // appears, each edit is carried as it happens, and onChange nets
        // what those miss as a whole-text replace.
        TextInput({ text: this.imeText })
          .id(`mygoIme${this.windowId}`)
          .position({ x: this.imeX, y: this.imeY })
          .width(Math.max(this.imeW, 24))
          .height(Math.max(this.imeH, 24))
          .opacity(0.02)
          .caretColor(Color.Transparent)
          .defaultFocus(true)
          .enableKeyboardOnFocus(true)
          .onAppear(() => {
            // As the main page: take the focus once, on mount.
            console.info(`MYGOIME appear overlay${this.windowId}`);
            focusControl.requestFocus(`mygoIme${this.windowId}`);
          })
          .onFocus(() => {
            console.info(`MYGOIME focus overlay${this.windowId}`);
          })
          .onWillInsert((v: InsertValue): boolean => {
            subImeMirror = subImeMirror.slice(0, v.insertOffset) + v.insertValue + subImeMirror.slice(v.insertOffset);
            native.textInputEvent(JSON.stringify({
              text: v.insertValue, composing: false,
              from: v.insertOffset, to: v.insertOffset, win: this.windowId
            }));
            return true;
          })
          .onWillDelete((v: DeleteValue): boolean => {
            const n = v.deleteValue.length;
            const from = v.direction === TextDeleteDirection.BACKWARD ? v.deleteOffset - n : v.deleteOffset;
            subImeMirror = subImeMirror.slice(0, from) + subImeMirror.slice(from + n);
            native.textInputEvent(JSON.stringify({
              text: '', composing: false, from: from, to: from + n, win: this.windowId
            }));
            return true;
          })
          .onChange((v: string) => {
            if (v !== subImeMirror) {
              native.textInputEvent(JSON.stringify({ text: v, composing: false, from: 0, to: 0, win: this.windowId, full: true }));
            }
            subImeMirror = v;
          })
          .onKeyEvent((e: KeyEvent) => {
            if (imeKeyForContent(e, this.windowId)) {
              e.stopPropagation();
            }
          })
          .onBlur(() => {
            // As the main page: the focus stays where the user pointed.
            console.info(`MYGOIME blur overlay${this.windowId}`);
          })
      }
    }
    .width('100%')
    .height('100%')
  }
}
