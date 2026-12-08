const localeCodes =
  "af sq am ar an hy ast az eu be bn bs br bg ca ckb zh zh-HK zh-CN zh-TW co hr cs da nl en en-AU en-CA en-IN en-NZ en-ZA en-GB en-US eo et fo fil fi fr fr-CA fr-FR fr-CH gl ka de de-AT de-DE de-LI de-CH el gn gu ha haw he hi hu is id ia ga it it-IT it-CH ja kn kk km ko ku ky lo la lv ln lt mk ms ml mt mr mn ne no nb nn oc or om ps fa pl pt pt-BR pt-PT pa qu ro mo rm ru gd sr sh sn sd si sk sl so st es es-AR es-419 es-MX es-ES es-US su sw sv tg ta tt te th ti to tr tk tw uk ur ug uz vi wa cy fy xh yi yo zu".split(
    " ",
  );

const languages = new Intl.DisplayNames(["en"], { type: "language" });
export const dateFormats = Intl.DateTimeFormat.supportedLocalesOf(localeCodes)
  .map((code) => ({ code, name: languages.of(code) ?? code }))
  .sort((a, b) => a.name.localeCompare(b.name));

export const zones = ["UTC", ...Intl.supportedValuesOf("timeZone")];
export const weekdays = [
  "Monday",
  "Tuesday",
  "Wednesday",
  "Thursday",
  "Friday",
  "Saturday",
  "Sunday",
].map((name, index) => ({ name, day: (index + 1) % 7 }));
