export function download(name, body, type = 'application/json') {
  const href = URL.createObjectURL(new Blob([body], {
    type
  }));
  const link = document.createElement('a');
  link.href = href;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
}
export function fileLink(name, data, mime, label) {
  const link = document.createElement('a');
  link.download = name;
  link.href = `data:${mime};base64,${data}`;
  link.textContent = label;
  return link;
}
export function rawLink(label = '下载当前 RAW') {
  const link = document.createElement('a');
  link.download = 'sample.raw';
  link.href = '/api/sample.raw';
  link.textContent = label;
  return link;
}
