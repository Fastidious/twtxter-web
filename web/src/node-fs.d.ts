// The one Node API the tests use (reading a stylesheet from disk), without
// bringing Node's globals into the browser code's types.
declare module "node:fs" {
  export function readFileSync(path: string | URL, encoding: "utf8"): string;
}
