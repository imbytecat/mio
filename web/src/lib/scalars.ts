import { isScalar, Scalar, type ScalarTag, type SchemaOptions, type Tags } from 'yaml'

// An edit writes the whole text anew, and what it did not touch has to come
// out as it was. The library writes a number the way JavaScript does, though:
// 0123 as 123, and 12345678901234567890 with zeros at its end, be it a
// password or a name. A number like that is read as the text it is written
// as, and so is every key, which is a name whatever it looks like. Such a
// text goes back without quotes, where any other needs them.

const TEXT = 'tag:yaml.org,2002:str'

/** Reads the numbers JavaScript writes in another way as text. Hex and the like are never written. */
const asWritten = ({ format, identify, ...tag }: ScalarTag): ScalarTag => ({
  ...tag,
  ...(identify && !format ? { identify } : {}),
  resolve(text, onError, options) {
    const read = tag.resolve(text, onError, options)
    return String(isScalar(read) ? read.value : read) === text ? read : text
  },
})

export const SCALARS: SchemaOptions = {
  customTags(tags) {
    const known = tags.filter((t): t is ScalarTag => typeof t === 'object' && !t.collection)
    /** What without quotes is something else than text. */
    const special = new RegExp(known.flatMap((t) => t.test?.source ?? []).join('|'))
    const same = ({ type, source = '', value }: Scalar) =>
      type === Scalar.PLAIN && source === value && special.test(source)
    return tags.flatMap<Tags[number]>((t) => {
      if (typeof t !== 'object' || t.collection) return t
      if (/:(int|float)$/.test(t.tag)) return asWritten(t)
      if (t.tag !== TEXT) return t
      const text: ScalarTag = {
        ...t,
        stringify: (node, ...rest) => (same(node) ? node.source! : t.stringify!(node, ...rest)),
      }
      return [text, { tag: TEXT, default: 'key', test: special, resolve: (key) => key }]
    })
  },
}
