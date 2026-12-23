import native from 'libentry.so';
import { display } from '@kit.ArkUI';
import { windowIds } from './windows';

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
  @StorageLink('imeText') imeText: string = '';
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
  }

  build() {
    Stack() {
      XComponent({ id: `mygo${this.windowId}`, type: 'surface', libraryname: 'entry' })
        .width('100%')
        .height('100%')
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
        TextInput({ text: this.imeText })
          .position({ x: this.imeX, y: this.imeY })
          .width(this.imeW)
          .height(this.imeH)
          .opacity(0.02)
          .caretColor(Color.Transparent)
          .onChange((v: string) => {
            native.textInputEvent(JSON.stringify({ text: v, composing: false, from: 0, to: 0, win: this.windowId }));
          })
      }
    }
    .width('100%')
    .height('100%')
  }
}
