// What each provider embeds, for Admin → Integrations (texts only; the
// matching rules are in providers.ts).
export interface EmbedHelp {
  what: string;
  /** An address as people copy it. */
  example: string;
  /** How the page has to be shared for readers to see it. */
  sharing: string;
}

const GOOGLE_SHARING = "Shared with anyone who has the link, or published to the web.";

export const EMBED_HELP: Readonly<Record<string, EmbedHelp>> = {
  youtube: {
    what: "Videos, Shorts, live streams and playlists",
    example: "https://www.youtube.com/watch?v=M7lc1UVf-VE",
    sharing: "Public or unlisted, with embedding allowed.",
  },
  vimeo: {
    what: "Videos",
    example: "https://vimeo.com/76979871",
    sharing: "The video's privacy settings must allow embedding.",
  },
  loom: {
    what: "Recordings",
    example: "https://www.loom.com/share/e5b8c04bca094dd8a5507925ab887002",
    sharing: "Shared with anyone who has the link.",
  },
  figma: {
    what: "Designs, prototypes, FigJam boards and slides",
    example: "https://www.figma.com/design/nrPSsILSYjesyc5UHjYYa4/Name",
    sharing: "Anyone with the link can view.",
  },
  drawio: {
    what: "Diagrams opened from Google Drive or a web address",
    example: "https://app.diagrams.net/#Uhttps%3A%2F%2Fexample.com%2Fflow.drawio",
    sharing: "The diagram file must open without signing in.",
  },
  googledocs: {
    what: "Documents",
    example: "https://docs.google.com/document/d/195j9eDD3ccgjQRttHhJPymLJUCOUjs-jmwTrekvdjFE/edit",
    sharing: GOOGLE_SHARING,
  },
  googlesheets: {
    what: "Spreadsheets, opened on the sheet in the address",
    example:
      "https://docs.google.com/spreadsheets/d/1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms/edit#gid=0",
    sharing: GOOGLE_SHARING,
  },
  googleslides: {
    what: "Presentations",
    example:
      "https://docs.google.com/presentation/d/1EAYk18WDjIG-zp_0vLm3CsfQh_i8eXc67Jo2O9C6Vuc/edit",
    sharing: GOOGLE_SHARING,
  },
  codepen: {
    what: "Pens, showing the result",
    example: "https://codepen.io/chriscoyier/pen/gfdDu",
    sharing: "Public pens.",
  },
};
