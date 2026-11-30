export function sampleRay(image, input, replace) {
  image.style.cursor = 'crosshair';
  image.tabIndex = 0;
  image.setAttribute('aria-label', '点击投影取样，按 Enter 取中心探针');
  image.addEventListener('click', event => {
    const rect = image.getBoundingClientRect();
    replace({
      ...input,
      probe: [(event.clientX - rect.left) / rect.width, (event.clientY - rect.top) / rect.height]
    });
  });
  image.addEventListener('keydown', event => {
    if (event.key === 'Enter') replace({
      ...input,
      probe: [.5, .5]
    });
  });
}
