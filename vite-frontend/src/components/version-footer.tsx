import { useEffect, useState } from "react";

import { siteConfig } from "@/config/site";
import { getAdminFlag } from "@/utils/session";
import {
  UPDATE_CHANNEL_CHANGED_EVENT,
  type UpdateReleaseChannel,
  getLatestVersionByChannel,
  getUpdateReleaseChannel,
  hasVersionUpdate,
  isComparableVersion,
} from "@/utils/version-update";

const FALLBACK_GITHUB_REPO = "https://github.com/catlemoncat/FLVX-Plus";

interface VersionFooterProps {
  version: string;
  containerClassName?: string;
  versionClassName?: string;
  /** @deprecated The "Powered by" attribution is no longer rendered. */
  poweredClassName?: string;
  updateBadgeClassName?: string;
}

export function VersionFooter({
  version,
  containerClassName,
  versionClassName,
  updateBadgeClassName,
}: VersionFooterProps) {
  const [channel, setChannel] = useState<UpdateReleaseChannel>(
    getUpdateReleaseChannel(),
  );
  const [updateAvailable, setUpdateAvailable] = useState(false);
  const [latestUpdateVersion, setLatestUpdateVersion] = useState<string | null>(
    null,
  );

  useEffect(() => {
    const handleChannelChange = () => {
      setChannel(getUpdateReleaseChannel());
    };

    window.addEventListener(UPDATE_CHANNEL_CHANGED_EVENT, handleChannelChange);
    window.addEventListener("storage", handleChannelChange);

    return () => {
      window.removeEventListener(
        UPDATE_CHANNEL_CHANGED_EVENT,
        handleChannelChange,
      );
      window.removeEventListener("storage", handleChannelChange);
    };
  }, []);

  useEffect(() => {
    let active = true;

    const reset = () => {
      setUpdateAvailable(false);
      setLatestUpdateVersion(null);
    };

    // Only an admin can act on an update, and a build without a numeric
    // version (dev / beta / local) has nothing to compare against: skip the
    // GitHub round-trip entirely in both cases.
    if (!getAdminFlag() || !isComparableVersion(version)) {
      reset();

      return;
    }

    const checkUpdate = async () => {
      let latestVersion: string | null = null;

      try {
        latestVersion = await getLatestVersionByChannel(
          channel,
          siteConfig.github_repo || FALLBACK_GITHUB_REPO,
        );
      } catch {
        latestVersion = null;
      }

      if (!active) {
        return;
      }

      if (!latestVersion) {
        reset();

        return;
      }

      const hasUpdate = hasVersionUpdate(version, latestVersion);

      setUpdateAvailable(hasUpdate);
      setLatestUpdateVersion(hasUpdate ? latestVersion : null);
    };

    void checkUpdate();

    return () => {
      active = false;
    };
  }, [channel, version]);

  return (
    <div className={containerClassName}>
      <p className={versionClassName}>
        v{version}
        {updateAvailable && latestUpdateVersion && (
          <span className={updateBadgeClassName} role="status">
            {latestUpdateVersion}
          </span>
        )}
      </p>
    </div>
  );
}
