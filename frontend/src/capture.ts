// Recording state and its one button, for whichever page is shown: what the
// source says now, and one command at a time. A newer read, command or stop
// supersedes earlier answers.

import type { CaptureControl, PauseFor } from './data/source.ts';
import { both, words } from './i18n/words.ts';
import { pausedText } from './ui/pause.ts';

const t = words({
  demo: both('这是示例数据，没有在记录', 'This is sample data. Nothing is recorded'),
  unknown: both('读不到记录状态', 'Couldn’t read the recording status'),
  needsApp: both('需要在桌面端里操作', 'This needs the desktop app'),
  resumed: both('继续记录了', 'Recording resumed'),
  paused: both('暂停了', 'Paused'),
  failed: both('没有成功，再试一次', 'That didn’t work. Try again'),
});

export type CaptureView = 'none' | 'demo' | 'off' | 'loading' | 'recording' | 'paused' | 'retrying' | 'error';

export interface Recorder {
  readonly view: CaptureView;
  readonly busy: boolean;
  /** The pause button asks how long. */
  readonly timed?: boolean;
  /** Of a pause with an end, when that is; else ''. */
  readonly resumes?: string;
  read(): Promise<void>;
  /** Pause or resume. Without that ability it says why. */
  toggle(length?: PauseFor): Promise<void>;
  stop(): void;
}

/** `say` hears why nothing happened, `done` what did; who shows the change anyway gives a `done` that says nothing. */
export function createRecorder(control: CaptureControl | undefined, start: CaptureView, changed: () => void, say: (text: string) => void, done: (text: string) => void = say): Recorder {
  let view = start, busy = false, seq = 0;
  return {
    get view() { return view; },
    get busy() { return busy; },
    get timed() { return control?.timed === true; },
    get resumes() { return view === 'paused' ? control?.resumes?.() ?? '' : ''; },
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
    async toggle(length) {
      if (busy) return;
      if (!control || (view !== 'recording' && view !== 'paused')) {
        say(view === 'demo' ? t.demo : view === 'error' ? t.unknown : t.needsApp);
        return;
      }
      busy = true;
      changed();
      const id = ++seq;
      try {
        const v = await control.setPaused(view === 'recording', view === 'recording' ? length : undefined);
        if (id !== seq) return;
        view = v;
        const until = v === 'paused' ? control.resumes?.() ?? '' : '';
        done(v === 'recording' ? t.resumed : until ? pausedText(until) : t.paused);
      } catch {
        if (id !== seq) return;
        say(t.failed);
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
