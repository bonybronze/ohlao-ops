// Local typing shim: upstream dom-snapshot.ts reads boxDecorationBreak,
// which the pinned TypeScript DOM lib does not declare yet.
interface CSSStyleDeclaration {
  boxDecorationBreak: string
}
