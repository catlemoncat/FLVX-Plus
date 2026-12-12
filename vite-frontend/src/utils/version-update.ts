export type UpdateReleaseChannel = "stable" | "dev";

export const UPDATE_CHANNEL_STORAGE_KEY = "update-release-channel";
export const UPDATE_CHANNEL_CHANGED_EVENT = "updateReleaseChannelChanged";

const CHANNEL_STABLE: UpdateReleaseChannel = "stable";
const CHANNEL_DEV: UpdateReleaseChannel = "dev";

const stableVersionPattern = /^\d+(?:\.\d+)+$/;
const testKeywordPattern = /(alpha|beta|rc)/i;

// The GitHub release list changes rarely; one lookup per browser every few
// hours is plenty and keeps the unauthenticated API quota (60/h per IP) safe
// even on a panel with many admins behind one NAT.
const VERSION_CACHE_TTL_MS = 6 * 60 * 60 * 1000;

export const VERSION_CHECK_STORAGE_KEY = "flvx_version_check";

type ReleaseItem = {
  tag_name?: string;
  draft?: boolean;
};

type LatestVersionCacheEntry = {
  value: string | null;
  expiresAt: number;
};

type PersistedVersionCache = Partial<
  Record<UpdateReleaseChannel, LatestVersionCacheEntry>
>;

const latestVersionCache: Record<
  UpdateReleaseChannel,
  LatestVersionCacheEntry
> = {
  stable: { value: null, expiresAt: 0 },
  dev: { value: null, expiresAt: 0 },
};

const readPersistedCache = (): PersistedVersionCache => {
  if (typeof window === "undefined") {
    return {};
  }

  try {
    const raw = localStorage.getItem(VERSION_CHECK_STORAGE_KEY);

    if (!raw) {
      return {};
    }

    const parsed = JSON.parse(raw) as unknown;

    return parsed && typeof parsed === "object"
      ? (parsed as PersistedVersionCache)
      : {};
  } catch {
    return {};
  }
};

const readCachedLatestVersion = (
  channel: UpdateReleaseChannel,
  now: number,
): LatestVersionCacheEntry | null => {
  const inMemory = latestVersionCache[channel];

  if (inMemory.expiresAt > now) {
    return inMemory;
  }

  const persisted = readPersistedCache()[channel];

  if (
    persisted &&
    typeof persisted.expiresAt === "number" &&
    persisted.expiresAt > now &&
    (persisted.value === null || typeof persisted.value === "string")
  ) {
    latestVersionCache[channel] = persisted;

    return persisted;
  }

  return null;
};

const writeCachedLatestVersion = (
  channel: UpdateReleaseChannel,
  entry: LatestVersionCacheEntry,
): void => {
  latestVersionCache[channel] = entry;

  if (typeof window === "undefined") {
    return;
  }

  try {
    const persisted = readPersistedCache();

    persisted[channel] = entry;
    localStorage.setItem(VERSION_CHECK_STORAGE_KEY, JSON.stringify(persisted));
  } catch {
    // localStorage unavailable (private mode, quota): in-memory cache suffices.
  }
};

const normalizeChannel = (
  value: string | null | undefined,
): UpdateReleaseChannel => {
  return value === CHANNEL_DEV ? CHANNEL_DEV : CHANNEL_STABLE;
};

export const getUpdateReleaseChannel = (): UpdateReleaseChannel => {
  if (typeof window === "undefined") {
    return CHANNEL_STABLE;
  }

  return normalizeChannel(localStorage.getItem(UPDATE_CHANNEL_STORAGE_KEY));
};

export const setUpdateReleaseChannel = (
  channel: UpdateReleaseChannel,
): void => {
  if (typeof window === "undefined") {
    return;
  }

  localStorage.setItem(UPDATE_CHANNEL_STORAGE_KEY, normalizeChannel(channel));
  window.dispatchEvent(new Event(UPDATE_CHANNEL_CHANGED_EVENT));
};

const normalizeTag = (tag: string): string => {
  return tag.trim().replace(/^v/i, "");
};

type ReleaseTagChannel = UpdateReleaseChannel | null;

const releaseChannelFromTag = (tag: string): ReleaseTagChannel => {
  const normalizedTag = normalizeTag(tag).toLowerCase();

  if (!normalizedTag) {
    return null;
  }

  if (stableVersionPattern.test(normalizedTag)) {
    return CHANNEL_STABLE;
  }

  if (testKeywordPattern.test(normalizedTag)) {
    return CHANNEL_DEV;
  }

  return null;
};

type VersionParts = {
  numbers: number[];
  stageRank: number;
  stageNumber: number;
};

const parseVersionParts = (version: string): VersionParts => {
  const normalized = normalizeTag(version).toLowerCase();
  const numberMatches = normalized.match(/\d+/g) || [];
  const numbers = numberMatches.map((item) => Number.parseInt(item, 10));

  let stageRank = 0;

  if (normalized.includes("rc")) {
    stageRank = 3;
  } else if (normalized.includes("beta")) {
    stageRank = 2;
  } else if (normalized.includes("alpha")) {
    stageRank = 1;
  } else if (stableVersionPattern.test(normalized)) {
    stageRank = 4;
  }

  const stageNumberMatch = normalized.match(/(?:alpha|beta|rc)[.-]?(\d+)/);
  const stageNumber = stageNumberMatch
    ? Number.parseInt(stageNumberMatch[1], 10)
    : 0;

  return {
    numbers,
    stageRank,
    stageNumber,
  };
};

/**
 * A version can only be compared against release tags when it carries at
 * least one numeric component. Build labels such as "beta", "dev" or
 * "plus-local" have none; comparing them would read as 0.0.0 and flag every
 * release as an update.
 */
export const isComparableVersion = (version: string): boolean => {
  return parseVersionParts(version).numbers.length > 0;
};

export const compareVersions = (left: string, right: string): number => {
  const a = parseVersionParts(left);
  const b = parseVersionParts(right);
  const maxLength = Math.max(a.numbers.length, b.numbers.length);

  for (let i = 0; i < maxLength; i += 1) {
    const aValue = a.numbers[i] || 0;
    const bValue = b.numbers[i] || 0;

    if (aValue !== bValue) {
      return aValue - bValue;
    }
  }

  if (a.stageRank !== b.stageRank) {
    return a.stageRank - b.stageRank;
  }

  if (a.stageNumber !== b.stageNumber) {
    return a.stageNumber - b.stageNumber;
  }

  return 0;
};

const repoPathFromUrl = (repoUrl: string): string | null => {
  try {
    const parsed = new URL(repoUrl);
    const segments = parsed.pathname
      .replace(/\.git$/i, "")
      .split("/")
      .filter(Boolean);

    if (segments.length < 2) {
      return null;
    }

    return `${segments[0]}/${segments[1]}`;
  } catch {
    return null;
  }
};

export const getLatestVersionByChannel = async (
  channel: UpdateReleaseChannel,
  repoUrl: string,
): Promise<string | null> => {
  const normalizedChannel = normalizeChannel(channel);
  const now = Date.now();
  const cached = readCachedLatestVersion(normalizedChannel, now);

  if (cached) {
    return cached.value;
  }

  const repoPath = repoPathFromUrl(repoUrl);

  if (!repoPath) {
    return null;
  }

  // Never let this reject: GitHub may be unreachable (blocked network, offline
  // panel) and a failed version check must not surface as an unhandled error.
  // A failure is remembered for the same TTL so the page does not retry on
  // every navigation.
  try {
    const response = await fetch(
      `https://api.github.com/repos/${repoPath}/releases?per_page=50`,
      {
        headers: {
          Accept: "application/vnd.github+json",
        },
      },
    );

    if (!response.ok) {
      writeCachedLatestVersion(normalizedChannel, {
        value: null,
        expiresAt: now + VERSION_CACHE_TTL_MS,
      });

      return null;
    }

    const releases = (await response.json()) as unknown;
    const candidateTags = (Array.isArray(releases) ? releases : [])
      .filter(
        (release): release is ReleaseItem =>
          Boolean(release) &&
          typeof release === "object" &&
          !(release as ReleaseItem).draft &&
          typeof (release as ReleaseItem).tag_name === "string",
      )
      .map((release) => (release.tag_name || "").trim())
      .filter((tag) => releaseChannelFromTag(tag) === normalizedChannel);

    const latest =
      candidateTags.length > 0
        ? candidateTags.sort((a, b) => compareVersions(b, a))[0]
        : null;

    writeCachedLatestVersion(normalizedChannel, {
      value: latest,
      expiresAt: now + VERSION_CACHE_TTL_MS,
    });

    return latest;
  } catch {
    writeCachedLatestVersion(normalizedChannel, {
      value: null,
      expiresAt: now + VERSION_CACHE_TTL_MS,
    });

    return null;
  }
};

export const hasVersionUpdate = (
  currentVersion: string,
  latestVersion: string,
): boolean => {
  if (!isComparableVersion(currentVersion)) {
    return false;
  }

  return (
    compareVersions(normalizeTag(currentVersion), normalizeTag(latestVersion)) <
    0
  );
};
