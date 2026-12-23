import native from 'libentry.so';
import { display } from '@kit.ArkUI';
import { windowIds } from './windows';

// A MyGo window beyond the first: its own OS window, its own XComponent.
// MyGo draws into it exactly as it draws into the main one.
@Entry
@Component
struct SubWindow {
  @State windowId: number = 1;
  @State density: number = 1;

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
    }
    .width('100%')
    .height('100%')
  }
}
