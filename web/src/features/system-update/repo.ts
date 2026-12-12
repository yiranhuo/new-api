/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

/**
 * Where "system update" looks for new builds.
 *
 * This is the one place that names the release source. A fork that publishes
 * its own binaries changes it here (or at build time through
 * VITE_UPDATE_REPO) and the update checker, the release link and the release
 * notes all follow.
 */
export const UPDATE_REPO =
  (import.meta.env.VITE_UPDATE_REPO as string | undefined)?.trim() ||
  'yiranhuo/new-api'

export const UPDATE_RELEASES_URL = `https://api.github.com/repos/${UPDATE_REPO}/releases?per_page=100`

export function getUpdateReleasePageUrl(tagName: string): string {
  return `https://github.com/${UPDATE_REPO}/releases/tag/${encodeURIComponent(tagName)}`
}

export function getUpdateReleasesIndexUrl(): string {
  return `https://github.com/${UPDATE_REPO}/releases`
}
