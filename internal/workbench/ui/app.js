import { get, loadSample, updateView, undo, redo } from './http.js';
import { mount } from './form.js';
import { editor } from './request.js';
import { status } from './status.js';
import { download } from './download.js';
import { present } from './result.js';
import { bindAsset } from './asset.js';
import { cleanupPanel } from './cleanup.js';

const byId = id => document.getElementById(id);
const form = byId('controls');
const save = byId('save');
const target = byId('result');
const cleanupArea = byId('cleanup');
const message = status(byId('status'));
const undoButton = byId('undo');
const redoButton = byId('redo');
const report = error => message(error.message, true);

// live mirrors the server's current sample: version and history flags arrive
// with every response and drive the undo/redo buttons.
let live = {
  version: 0,
  undo: false,
  redo: false
};
let view = null;
let output = null;
let revision = 0;

const edit = editor(byId('request'), byId('json-file'), () => {}, report);
const setFields = mount(form, (key, value) => {
  try {
    const next = {
      ...edit.read(),
      [key]: value
    };
    edit.write(next);
    if (view) editView({ [key]: value });
  } catch (error) {
    report(error);
  }
});

const set = value => {
  edit.write(value);
  setFields(value);
};

const refreshHistory = () => {
  undoButton.disabled = !live.undo;
  redoButton.disabled = !live.redo;
};

const panel = cleanupPanel(cleanupArea, {
  view: () => ({ clip: view.clip, resolution: view.resolution, version: live.version }),
  previewed: data => {
    live = { version: data.version, undo: data.undo, redo: data.redo };
    output = data;
    present(target, data, edit.read(), replacement => editView({ probe: replacement.probe }));
    refreshHistory();
  },
  applied: data => {
    adopt(data);
    message(`已确认清理；候选 ${data.candidates} 个，样品版本 ${data.version}`);
  }
});

// adopt renders a sample payload that already came from the server.
function adopt(data, note = '') {
  live = { version: data.version, undo: data.undo, redo: data.redo };
  output = data;
  present(target, data, edit.read(), replacement => editView({ probe: replacement.probe }));
  refreshHistory();
  save.disabled = false;
  cleanupArea.hidden = false;
  if (note) message(note);
}

const reportFor = (error, id) => {
  if (id === revision) report(error);
};

// loadRequest makes a posted request define the current sample. The server
// returns the rendered body; the client never holds voxels for editing.
async function loadRequest(input) {
  const id = ++revision;
  save.disabled = true;
  message('载入样品中…');
  try {
    const data = await loadSample(input);
    if (id !== revision) return;
    view = pickView(input);
    set(input);
    adopt(data, '样品已载入');
    panel.reset();
    panel.refresh();
  } catch (error) {
    reportFor(error, id);
  }
}

const pickView = source => ({
  mode: source.mode,
  yaw: source.yaw,
  pitch: source.pitch,
  clip: source.clip,
  resolution: source.resolution,
  density: source.density,
  probe: source.probe,
  palette: source.palette
});

// editView sends new render settings for the current body. Preview, slice and
// probe follow the live (possibly edited) body because the server renders it.
async function editView(patch) {
  const id = ++revision;
  message('更新视图中…');
  const next = { ...view, ...patch };
  if (patch.probe) next.probe = patch.probe;
  try {
    const data = await updateView(next);
    if (id !== revision) return;
    view = next;
    set({ ...edit.read(), ...pickView(next) });
    adopt(data);
    message('视图已更新');
    panel.refresh();
  } catch (error) {
    reportFor(error, id);
  }
}

async function reset() {
  const id = ++revision;
  try {
    const input = await get('/api/demo');
    if (id === revision) await loadRequest(input);
  } catch (error) {
    reportFor(error, id);
  }
}

form.addEventListener('submit', event => {
  event.preventDefault();
  try {
    loadRequest(edit.read());
  } catch (error) {
    report(error);
  }
});

byId('demo').addEventListener('click', reset);
undoButton.addEventListener('click', async () => {
  try {
    const data = await undo();
    adopt(data, '已撤销');
    panel.invalidate('已撤销，请重新生成预览。');
  } catch (error) {
    report(error);
  }
});
redoButton.addEventListener('click', async () => {
  try {
    const data = await redo();
    adopt(data, '已重做');
    panel.invalidate('已重做，请重新生成预览。');
  } catch (error) {
    report(error);
  }
});
save.addEventListener('click', () => download('voxel-aperture-result.json', JSON.stringify(output, null, 2)));
bindAsset(byId('asset'), edit.read, set, report, loadRequest);
undoButton.disabled = true;
redoButton.disabled = true;
reset();
