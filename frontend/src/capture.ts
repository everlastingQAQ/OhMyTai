// Recording state and its one button, for whichever page is shown: what the
// source says now, and one command at a time. A newer read, command or stop
// supersedes earlier answers.

import type { CaptureControl } from './data/source.ts';

export type CaptureView = 'none' | 'demo' | 'off' | 'loading' | 'recording' | 'paused' | 'retrying' | 'error';

export interface Recorder {
  readonly view: CaptureView;
  readonly busy: boolean;
  read(): Promise<void>;
  /** Pause or resume. Without that ability it says why. */
  toggle(): Promise<void>;
  stop(): void;
}

export function createRecorder(control: CaptureControl | undefined, start: CaptureView, changed: () => void, say: (text: string) => void): Recorder {
  let view = start, busy = false, seq = 0;
  return {
    get view() { return view; },
    get busy() { return busy; },
    async read() {
      if (!control || busy) return;
      const id = ++seq;
      let v: CaptureView;
      try { v = await control.state(); } catch { v = 'error'; }
      // A command sent meanwhile is newer than this answer.
      if (id !== seq || busy) return;
      view = v;
      changed();
    },
    async toggle() {
      if (busy) return;
      if (!control || (view !== 'recording' && view !== 'paused')) {
        say(view === 'demo' ? '这是示例数据，没有在记录' : view === 'error' ? '读不到记录状态' : '需要在桌面端里操作');
        return;
      }
      busy = true;
      changed();
      const id = ++seq;
      try {
        const v = await control.setPaused(view === 'recording');
        if (id !== seq) return;
        view = v;
        say(v === 'paused' ? '暂停了' : '继续记录了');
      } catch {
        if (id !== seq) return;
        say('没有成功，再试一次');
        // What it really is now.
        try { view = await control.state(); } catch { view = 'error'; }
      }
      if (id !== seq) return;
      busy = false;
      changed();
    },
    stop() { seq++; },
  };
}
