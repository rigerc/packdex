const stage = process.env.NODE_ENV || "dev"
const isProduction = stage === "production"

export default {
  url: isProduction ? "https://rigerc.github.io" : "http://localhost:4321",
  basePath: isProduction ? "/packdex" : "/",
  github: "https://github.com/rigerc/packdex/",
  githubDocs: "https://github.com/rigerc/packdex/",
  title: "packdex",
  description: "Build and maintain NeoForge modpacks for Modrinth and CurseForge.",
}
