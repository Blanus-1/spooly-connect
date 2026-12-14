// Nur die eine Funktion, die wir brauchen. Ein eigenes Typpaket lohnt nicht.
declare module 'qrcode' {
  interface Options {
    type?: 'svg';
    margin?: number;
    errorCorrectionLevel?: 'L' | 'M' | 'Q' | 'H';
  }
  const QRCode: {
    toString(text: string, options?: Options): Promise<string>;
  };
  export default QRCode;
}
