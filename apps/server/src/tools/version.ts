import packageJson from "../../package.json";

export class Version {
  private constructor(private readonly parts: number[]) {}

  static from(version: string) {
    return new Version(version.split(".").map((entry) => Number(entry)));
  }

  static thisOne() {
    return Version.from(packageJson.version as string);
  }

  toString() {
    return this.parts.join(".");
  }

  isNewerThan(version: Version) {
    for (let i = 0; i < Math.max(this.parts.length, version.parts.length); i += 1) {
      const currentPart = this.parts[i] ?? 0;
      const otherPart = version.parts[i] ?? 0;
      if (currentPart !== otherPart) {
        return currentPart > otherPart;
      }
    }
    return false;
  }
}
