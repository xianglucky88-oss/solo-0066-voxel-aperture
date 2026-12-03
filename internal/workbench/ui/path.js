export function getPath(object, path) {
  return path.split('.').reduce((value, key) => value == null ? undefined : value[key], object);
}
export function setPath(object, path, value) {
  const [head, ...rest] = path.split('.');
  const copy = {
    ...object
  };
  if (!rest.length) {
    if (value === null || value === undefined) delete copy[head];else copy[head] = value;
    return copy;
  }
  const child = setPath(object?.[head] == null || typeof object[head] !== 'object' ? {} : object[head], rest.join('.'), value);
  if (Object.keys(child).length === 0) delete copy[head];else copy[head] = child;
  return copy;
}
