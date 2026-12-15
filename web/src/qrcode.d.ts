// The part of qrcode the Access page uses.
declare module "qrcode" {
  export function create(text: string): {
    modules: { size: number; get(row: number, col: number): number };
  };
}
