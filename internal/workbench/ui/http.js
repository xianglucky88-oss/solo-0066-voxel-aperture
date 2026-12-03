export async function get(path, init) {
  const response = await fetch(path, init);
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || `HTTP ${response.status}`);
  return data;
}
export function post(path, body) {
  return get(path, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json'
    },
    body: JSON.stringify(body)
  });
}
export function loadSample(input) {
  return post('/api/sample', input);
}
export function updateView(view) {
  return post('/api/view', view);
}
export function undo() {
  return post('/api/undo', {});
}
export function redo() {
  return post('/api/redo', {});
}
export function previewCleanup(body) {
  return post('/api/cleanup/preview', body);
}
export function confirmCleanup(body) {
  return post('/api/cleanup/confirm', body);
}
