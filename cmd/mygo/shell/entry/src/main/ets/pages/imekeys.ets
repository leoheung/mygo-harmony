// The ime overlay's key policy, shared by every window's page.
import native from 'libentry.so';
import { inputMethod, InputMethodSubtype } from '@kit.IMEKit';

// The lone-Shift watch: a Shift that presses and releases with no other
// key between is the input method's own language toggle, which never
// fires while the overlay holds the session -- the page asks for it.
let shiftAlone: boolean = false;
let imeListed: boolean = false;
let imeProps: inputMethod.InputMethodProperty[] = [];

// The keys the content owns even while the overlay types. Escape closes,
// Tab moves, Ctrl/Alt/Super + key is a shortcut; the modifiers themselves
// ride along so the content sees the chord. Plain typing -- and Shift,
// the input method's language toggle -- stays with the input method.
const IME_MODS: number[] = [2045, 2046, 2047, 2048, 2072, 2073, 2076, 2077];
let ctrlHeld: boolean = false;
let altHeld: boolean = false;
let superHeld: boolean = false;

export function imeKeyForContent(e: KeyEvent, win: number): boolean {
  const c = e.keyCode;
  const down = e.type === KeyType.Down;
  console.info(`MYGOIME key win=${win} c=${c} ${down ? 'down' : 'up'}`);
  if (c === 2047 || c === 2048) {
    // Shift: watch for the lone tap, the language toggle. Any other key
    // between press and release makes it a plain shift (capitals).
    if (down) {
      shiftAlone = true;
    } else if (shiftAlone) {
      shiftAlone = false;
      toggleImeLanguage();
    }
    return false;
  }
  shiftAlone = false;
  if (c === 2072 || c === 2073) {
    ctrlHeld = down;
  } else if (c === 2045 || c === 2046) {
    altHeld = down;
  } else if (c === 2076 || c === 2077) {
    superHeld = down;
  }
  if (IME_MODS.indexOf(c) >= 0) {
    native.keyId(win, down ? 1 : 0, c);
    return false;
  }
  if (c === 2070 || c === 2049 || ctrlHeld || altHeld || superHeld) {
    // Escape and Tab never edit the field; a held Ctrl/Alt/Super makes
    // the key a shortcut (copy, paste, select-all), the content's own.
    native.keyId(win, down ? 1 : 0, c);
    return true;
  }
  return false;
}

async function toggleImeLanguage(): Promise<void> {
  try {
    const setting = inputMethod.getSetting();
    if (!imeListed) {
      imeProps = await setting.getInputMethods(true);
      imeListed = true;
      console.info(`MYGOIME methods: ${imeProps.map((p: inputMethod.InputMethodProperty): string => p.packageName).join(',')}`);
    }
    const cur = inputMethod.getCurrentInputMethod();
    const subs = await setting.listCurrentInputMethodSubtype();
    console.info(`MYGOIME cur=${cur.packageName} subs=${subs.map((t: InputMethodSubtype): string => `${t.id}/${t.language}`).join(',')}`);
    // First try the input method's own subtypes: Xiaoyi carries zh and en
    // as subtypes of one method, and Shift swaps them.
    if (subs.length > 1) {
      const curSub = inputMethod.getCurrentInputMethodSubtype();
      let next = subs[0];
      for (let i = 0; i < subs.length; i++) {
        if (subs[i].id === curSub.id) {
          next = subs[(i + 1) % subs.length];
          break;
        }
      }
      const ok = await inputMethod.switchCurrentInputMethodSubtype(next);
      console.info(`MYGOIME subtype ${curSub.id} -> ${next.id}: ${ok}`);
      return;
    }
    // Otherwise cycle the enabled input methods themselves.
    if (imeProps.length < 2) {
      console.info('MYGOIME one method, one subtype: nothing to toggle');
      return;
    }
    let next = imeProps[0];
    for (let i = 0; i < imeProps.length; i++) {
      if (imeProps[i].packageName === cur.packageName) {
        next = imeProps[(i + 1) % imeProps.length];
        break;
      }
    }
    const ok = await inputMethod.switchInputMethod(next);
    console.info(`MYGOIME switch ${cur.packageName} -> ${next.packageName}: ${ok}`);
  } catch (err) {
    console.error(`MYGOIME toggle failed: ${err}`);
  }
}
