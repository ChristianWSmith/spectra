// The telestration mark format, JS side. The Go package
// src/internal/annotation is the authority; this module runs the same rules, with
// the same rule codes, over the same fixture (frontend/test/fixtures/annotation-marks.json).
//
// A mark is a plain object. Only the fields of its kind are allowed:
//   common  id (UUID), kind, layer (pack layer id), color (palette key c1..c6)
//   line    curved, arrow, points (2 points straight, 3 curved: the middle is the control point)
//   circle  center [x, y], radius
//   cross, square, triangle  center [x, y], size
//   label   at [x, y], text (0-99 or one letter)
// Coordinates are world units. Nothing about time is stored.
//
// Errors are MarkError: a stable code (the rule) and the index of the mark that broke it
// (-1 for a rule about the whole array).

import { COLOR_KEYS } from './palette.js';

export const MAX_MARKS = 50;
export const MAX_ENCODED_BYTES = 64 * 1024;
export const MAX_COORD = 16384;
export const MAX_SHAPE_SIZE = 4096;

export const CODES = Object.freeze({
  TOO_LARGE: 'marks.too_large',
  MALFORMED: 'marks.malformed',
  TOO_MANY: 'marks.too_many',
  NOT_OBJECT: 'marks.not_object',
  UNKNOWN_KIND: 'marks.unknown_kind',
  UNKNOWN_FIELD: 'marks.unknown_field',
  MISSING_FIELD: 'marks.missing_field',
  BAD_TYPE: 'marks.bad_type',
  BAD_ID: 'marks.bad_id',
  DUPLICATE_ID: 'marks.duplicate_id',
  BAD_LAYER: 'marks.bad_layer',
  BAD_COLOR: 'marks.bad_color',
  BAD_POINT: 'marks.bad_point',
  POINT_COUNT: 'marks.point_count',
  ZERO_LENGTH: 'marks.zero_length',
  BAD_RADIUS: 'marks.bad_radius',
  BAD_SIZE: 'marks.bad_size',
  BAD_LABEL: 'marks.bad_label',
});

export class MarkError extends Error {
  constructor(code, index, field = '') {
    super(field ? `annotation marks[${index}].${field}: ${code}` : `annotation marks[${index}]: ${code}`);
    this.name = 'MarkError';
    this.code = code;
    this.index = index;
    this.field = field;
  }
}

// The kinds and the fields each one carries beside the common four. Same table as Go's kindFields.
const KIND_FIELDS = Object.freeze({
  line: ['curved', 'arrow', 'points'],
  circle: ['center', 'radius'],
  cross: ['center', 'size'],
  square: ['center', 'size'],
  triangle: ['center', 'size'],
  label: ['at', 'text'],
});
const COMMON_FIELDS = Object.freeze(['id', 'kind', 'layer', 'color']);

const UUID_RE = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/;
const LAYER_RE = /^[a-z0-9_]{1,32}$/;
const LABEL_RE = /^([0-9]{1,2}|[A-Za-z])$/;
const COLOR_SET = new Set(COLOR_KEYS);

const isPlainObject = (v) => v !== null && typeof v === 'object' && !Array.isArray(v);
const finiteCoord = (v) => Number.isFinite(v) && Math.abs(v) <= MAX_COORD;
const validSize = (v) => Number.isFinite(v) && v > 0 && v <= MAX_SHAPE_SIZE;

// Checks a value that must be [x, y] of JSON numbers; returns the pair.
function pairOf(value, index, field) {
  if (!Array.isArray(value)) throw new MarkError(CODES.BAD_TYPE, index, field);
  if (value.length !== 2) throw new MarkError(CODES.BAD_POINT, index, field);
  for (const n of value) {
    if (typeof n !== 'number') throw new MarkError(CODES.BAD_TYPE, index, field);
  }
  return [value[0], value[1]];
}

// Type-checks the fields of one kind and returns the mark's values in canonical shape.
function shapeOf(obj, index) {
  const kind = obj.kind;
  const out = { id: obj.id, kind, layer: obj.layer, color: obj.color };
  if (kind === 'line') {
    if (typeof obj.curved !== 'boolean') throw new MarkError(CODES.BAD_TYPE, index, 'curved');
    if (typeof obj.arrow !== 'boolean') throw new MarkError(CODES.BAD_TYPE, index, 'arrow');
    if (!Array.isArray(obj.points)) throw new MarkError(CODES.BAD_TYPE, index, 'points');
    out.curved = obj.curved;
    out.arrow = obj.arrow;
    out.points = obj.points.map((p) => pairOf(p, index, 'points'));
    return out;
  }
  if (kind === 'label') {
    out.at = pairOf(obj.at, index, 'at');
    if (typeof obj.text !== 'string') throw new MarkError(CODES.BAD_TYPE, index, 'text');
    out.text = obj.text;
    return out;
  }
  out.center = pairOf(obj.center, index, 'center');
  if (kind === 'circle') {
    if (typeof obj.radius !== 'number') throw new MarkError(CODES.BAD_TYPE, index, 'radius');
    out.radius = obj.radius;
  } else {
    if (typeof obj.size !== 'number') throw new MarkError(CODES.BAD_TYPE, index, 'size');
    out.size = obj.size;
  }
  return out;
}

// Value rules for one canonical mark. Same order as Go's validateMark.
function checkValues(m, index) {
  if (!UUID_RE.test(m.id)) throw new MarkError(CODES.BAD_ID, index, 'id');
  if (!LAYER_RE.test(m.layer)) throw new MarkError(CODES.BAD_LAYER, index, 'layer');
  if (!COLOR_SET.has(m.color)) throw new MarkError(CODES.BAD_COLOR, index, 'color');
  if (m.kind === 'line') {
    const want = m.curved ? 3 : 2;
    if (m.points.length !== want) throw new MarkError(CODES.POINT_COUNT, index, 'points');
    for (const [x, y] of m.points) {
      if (!finiteCoord(x) || !finiteCoord(y)) throw new MarkError(CODES.BAD_POINT, index, 'points');
    }
    for (let i = 0; i < m.points.length; i++) {
      for (let j = i + 1; j < m.points.length; j++) {
        const a = m.points[i];
        const b = m.points[j];
        if (a[0] === b[0] && a[1] === b[1]) throw new MarkError(CODES.ZERO_LENGTH, index, 'points');
      }
    }
  } else if (m.kind === 'label') {
    if (!finiteCoord(m.at[0]) || !finiteCoord(m.at[1])) throw new MarkError(CODES.BAD_POINT, index, 'at');
    if (!LABEL_RE.test(m.text)) throw new MarkError(CODES.BAD_LABEL, index, 'text');
  } else {
    if (!finiteCoord(m.center[0]) || !finiteCoord(m.center[1])) throw new MarkError(CODES.BAD_POINT, index, 'center');
    if (m.kind === 'circle') {
      if (!validSize(m.radius)) throw new MarkError(CODES.BAD_RADIUS, index, 'radius');
    } else if (!validSize(m.size)) {
      throw new MarkError(CODES.BAD_SIZE, index, 'size');
    }
  }
}

// validateMark(obj, index) → the canonical mark, or throws MarkError. obj is any parsed value.
export function validateMark(obj, index) {
  if (!isPlainObject(obj)) throw new MarkError(CODES.NOT_OBJECT, index);
  if (!Object.hasOwn(obj, 'kind')) throw new MarkError(CODES.MISSING_FIELD, index, 'kind');
  if (typeof obj.kind !== 'string') throw new MarkError(CODES.BAD_TYPE, index, 'kind');
  const fields = KIND_FIELDS[obj.kind];
  if (!fields) throw new MarkError(CODES.UNKNOWN_KIND, index, 'kind');
  const allowed = new Set([...COMMON_FIELDS, ...fields]);
  for (const key of Object.keys(obj)) {
    if (!allowed.has(key)) throw new MarkError(CODES.UNKNOWN_FIELD, index, key);
  }
  for (const f of [...COMMON_FIELDS, ...fields]) {
    if (!Object.hasOwn(obj, f) || obj[f] === undefined) throw new MarkError(CODES.MISSING_FIELD, index, f);
  }
  for (const f of COMMON_FIELDS) {
    if (typeof obj[f] !== 'string') throw new MarkError(CODES.BAD_TYPE, index, f);
  }
  const m = shapeOf(obj, index);
  checkValues(m, index);
  return m;
}

// validateMarks(array) → the canonical marks, or throws MarkError. The first broken mark wins.
export function validateMarks(marks) {
  if (!Array.isArray(marks)) throw new MarkError(CODES.MALFORMED, -1);
  if (marks.length > MAX_MARKS) throw new MarkError(CODES.TOO_MANY, -1);
  const out = marks.map((obj, i) => validateMark(obj, i));
  checkDuplicateIds(out);
  return out;
}

function checkDuplicateIds(marks) {
  const seen = new Set();
  marks.forEach((m, i) => {
    if (seen.has(m.id)) throw new MarkError(CODES.DUPLICATE_ID, i, 'id');
    seen.add(m.id);
  });
}

// parseMarks(text) → canonical marks. The byte length is checked before the JSON is parsed.
export function parseMarks(text) {
  if (typeof text !== 'string') throw new MarkError(CODES.MALFORMED, -1);
  if (new TextEncoder().encode(text).length > MAX_ENCODED_BYTES) throw new MarkError(CODES.TOO_LARGE, -1);
  let parsed;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new MarkError(CODES.MALFORMED, -1);
  }
  return validateMarks(parsed);
}

// Two decimals, and never negative zero (the same rule as Go's round2).
const round2 = (v) => {
  const r = Math.round(v * 100) / 100;
  return r === 0 ? 0 : r;
};

// roundMark(mark) → a copy with every number rounded to two decimals. Values of the wrong
// type pass through unchanged, so validateMark reports them with their own rule.
function roundMark(m) {
  const num = (v) => (typeof v === 'number' ? round2(v) : v);
  const pair = (p) => (Array.isArray(p) ? p.map(num) : p);
  const out = { ...m };
  if (m.kind === 'line' && Array.isArray(m.points)) out.points = m.points.map(pair);
  if (m.kind === 'label') out.at = pair(m.at);
  if (m.kind === 'circle' || m.kind === 'cross' || m.kind === 'square' || m.kind === 'triangle') {
    out.center = pair(m.center);
  }
  if (m.kind === 'circle') out.radius = num(m.radius);
  if (m.kind === 'cross' || m.kind === 'square' || m.kind === 'triangle') out.size = num(m.size);
  return out;
}

// encodeMarks(marks) → the canonical JSON text. Rounds, then validates the rounded values,
// so rounding can never store a mark that would not parse back.
export function encodeMarks(marks) {
  if (!Array.isArray(marks)) throw new MarkError(CODES.MALFORMED, -1);
  if (marks.length > MAX_MARKS) throw new MarkError(CODES.TOO_MANY, -1);
  const rounded = marks.map((m, i) => {
    if (!isPlainObject(m)) throw new MarkError(CODES.NOT_OBJECT, i);
    return validateMark(roundMark(m), i);
  });
  checkDuplicateIds(rounded);
  const text = JSON.stringify(rounded);
  if (new TextEncoder().encode(text).length > MAX_ENCODED_BYTES) throw new MarkError(CODES.TOO_LARGE, -1);
  return text;
}
