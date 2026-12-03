import { element, labeled } from './dom.js';
import { previewCleanup, confirmCleanup } from './http.js';

const clamp = value => Math.min(1, Math.max(0, value));

// cleanupPanel owns the two independent frames, their image-plane boxes and
// the one open preview. Every change to a frame or box closes the preview so
// the server's fingerprint can never confirm a stale selection.
export function cleanupPanel(target, context) {
  const frameCards = [{
    yaw: 0,
    pitch: 0,
    clip: '',
    bounds: [.15, .15, .85, .85]
  }, {
    yaw: 90,
    pitch: 0,
    clip: '',
    bounds: [.15, .15, .85, .85]
  }];
  let fingerprint = '';
  let busy = false;

  const previews = element('div');
  previews.className = 'views';
  const confirmButton = element('button', '确认清理');
  confirmButton.type = 'button';
  confirmButton.disabled = true;
  const previewButton = element('button', '生成预览');
  previewButton.type = 'button';
  const note = element('p', '');
  note.className = 'muted';

  const invalidate = text => {
    fingerprint = '';
    confirmButton.disabled = true;
    if (text) note.textContent = text;
  };

  const cards = frameCards.map((frame, index) => {
    const card = element('div');
    card.className = 'frame';
    const yaw = element('input');
    Object.assign(yaw, { type: 'number', min: -360, max: 360, step: 1, value: frame.yaw });
    const pitch = element('input');
    Object.assign(pitch, { type: 'number', min: -85, max: 85, step: 1, value: frame.pitch });
    const clip = element('input');
    Object.assign(clip, { type: 'number', min: .05, max: 1, step: .01, value: frame.clip, placeholder: '随主 Z' });
    const bounds = element('input');
    Object.assign(bounds, { type: 'text', value: frame.bounds.map(v => v.toFixed(2)).join(', ') });
    bounds.readOnly = true;
    const stage = element('div');
    stage.className = 'stage';
    const image = element('img');
    image.alt = `取景 ${index + 1} 预览`;
    const box = element('div');
    box.className = 'box';
    stage.append(image, box);
    stage.tabIndex = 0;
    stage.setAttribute('aria-label', `取景 ${index + 1} 选框，拖拽以框选`);
    const caption = element('figcaption', `取景 ${index + 1}`);
    card.append(caption, labeled('方位角', yaw), labeled('俯仰角', pitch), labeled('Z 裁切（留空随主 Z）', clip), labeled('选框 x0, y0, x1, y1', bounds), stage);

    const syncBox = () => {
      const [x0, y0, x1, y1] = frame.bounds;
      Object.assign(box.style, {
        left: `${x0 * 100}%`,
        top: `${y0 * 100}%`,
        width: `${(x1 - x0) * 100}%`,
        height: `${(y1 - y0) * 100}%`
      });
      bounds.value = frame.bounds.map(v => v.toFixed(2)).join(', ');
    };
    const changed = () => {
      invalidate('取景或选框已改变，请重新生成预览。');
      stage.classList.add('stale');
      confirmButton.disabled = true;
    };
    yaw.addEventListener('change', () => {
      frame.yaw = yaw.valueAsNumber;
      changed();
    });
    pitch.addEventListener('change', () => {
      frame.pitch = pitch.valueAsNumber;
      changed();
    });
    clip.addEventListener('change', () => {
      frame.clip = clip.value === '' ? '' : clip.valueAsNumber;
      changed();
    });

    // Drag anywhere over the thumbnail to draw a box; the capture on window
    // keeps tracking alive when the pointer leaves the element.
    let drag = null;
    const place = event => {
      const rect = stage.getBoundingClientRect();
      return [clamp((event.clientX - rect.left) / rect.width), clamp((event.clientY - rect.top) / rect.height)];
    };
    const move = event => {
      if (!drag || event.pointerId !== drag.id) return;
      const [x, y] = place(event);
      frame.bounds = [Math.min(drag.x, x), Math.min(drag.y, y), Math.max(drag.x, x), Math.max(drag.y, y)];
      syncBox();
    };
    const finish = event => {
      if (!drag || event.pointerId !== drag.id) return;
      drag = null;
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', finish);
      window.removeEventListener('pointercancel', finish);
      changed();
    };
    stage.addEventListener('pointerdown', event => {
      if (!event.isPrimary) return;
      event.preventDefault();
      const [x, y] = place(event);
      drag = { id: event.pointerId, x, y };
      window.addEventListener('pointermove', move);
      window.addEventListener('pointerup', finish);
      window.addEventListener('pointercancel', finish);
    });

    syncBox();
    previews.append(card);
    return { frame, image, stage };
  });

  const collect = () => ({
    cleanup: {
      frames: frameCards.map(frame => ({
        yaw: frame.yaw,
        pitch: frame.pitch,
        bounds: [...frame.bounds],
        clip: frame.clip === '' ? 0 : frame.clip
      }))
    }
  });

  const paint = list => cards.forEach(({ image, stage }, index) => {
    const data = list[index];
    if (!data) return;
    image.src = `data:image/png;base64,${data}`;
    stage.classList.remove('stale');
  });

  const refresh = async () => {
    if (busy) return;
    busy = true;
    previewButton.disabled = true;
    note.className = 'muted';
    note.textContent = '正在生成预览…';
    try {
      const { clip, resolution, version } = await context.view();
      const data = await previewCleanup({
        version,
        clip,
        resolution,
        ...collect()
      });
      paint(data.previews);
      fingerprint = data.fingerprint;
      confirmButton.disabled = data.candidates === 0;
      note.className = data.candidates === 0 ? 'error' : 'muted';
      note.textContent = data.candidates === 0
        ? '当前选框没有候选材料格，确认会被拒绝且不记录历史。'
        : `候选材料格 ${data.candidates} 个。确认将整批删除。`;
      context.previewed(data);
    } catch (error) {
      invalidate('');
      note.className = 'error';
      note.textContent = error.message;
    } finally {
      busy = false;
      previewButton.disabled = false;
    }
  };

  const confirm = async () => {
    if (busy || !fingerprint) return;
    busy = true;
    confirmButton.disabled = true;
    note.className = 'muted';
    note.textContent = '正在校验拓扑并应用…';
    try {
      const { clip, version } = await context.view();
      const data = await confirmCleanup({
        version,
        clip,
        fingerprint,
        ...collect()
      });
      fingerprint = '';
      note.className = 'muted';
      note.textContent = data.candidates
        ? `已整批删除 ${data.candidates} 个候选格并记录历史。继续清理前请重新生成预览。`
        : '已整批删除并记录历史。继续清理前请重新生成预览。';
      cards.forEach(({ stage }) => stage.classList.add('stale'));
      context.applied(data);
    } catch (error) {
      // A rejection or stale preview never changes the sample or history; the
      // panel keeps the selection so the user can adjust and preview again.
      invalidate('');
      note.className = 'error';
      note.textContent = error.message;
      confirmButton.disabled = !fingerprint;
    } finally {
      busy = false;
      previewButton.disabled = false;
    }
  };

  previewButton.addEventListener('click', refresh);
  confirmButton.addEventListener('click', confirm);

  const toolbar = element('div');
  toolbar.className = 'inline';
  toolbar.append(previewButton, confirmButton);
  target.append(
    element('h2', '清理预览'),
    element('p', '两个独立取景各自框选；只删除中心同时落在两框（含边界）及各自 Z 裁切内的材料格，并整批做拓扑校验。'),
    previews,
    toolbar,
    note
  );

  return {
    refresh,
    // A reload, undo, redo or new sample invalidates the open preview.
    invalidate: message => {
      invalidate(message || '样品已变化，请重新生成预览。');
      note.className = 'error';
      cards.forEach(({ stage }) => stage.classList.add('stale'));
    },
    reset: () => {
      invalidate('载入新样品后可重新生成预览。');
      cards.forEach(({ stage }) => {
        stage.classList.add('stale');
        const image = stage.querySelector('img');
        if (image) image.removeAttribute('src');
      });
    }
  };
}
