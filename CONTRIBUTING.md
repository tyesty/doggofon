# Working on Doggofon

## Reporting something

Bugs and ideas are welcome as an [issue](https://github.com/tyesty/doggofon/issues). For a bug, please say which version
runs (it is at the bottom of the settings), on what computer, with which camera, and what `docker compose logs --tail 50` says.
Remove addresses and passwords first. Security problems do not belong in an issue, see [SECURITY.md](SECURITY.md).

## Code from others

Pull requests are not accepted for now. The apps are distributed through Apple, whose terms do not go together with the
AGPL. That works because all the code of Doggofon itself has one author, who may do both. You are free to change Doggofon
for yourself and to pass it on under the [license](LICENSE).

## Rules

1. **`main` is always ready for release.** Work happens in a branch and is merged through a pull request with green tests.
2. **People only get releases.** The guides and the setup script load `compose.yaml` from the newest release, never from `main`.
3. **Every release says what is new**, and what to do when updating, in [CHANGELOG.md](CHANGELOG.md). Without that there is no release.
   What people notice when they use Doggofon also goes into [news.json](internal/news/news.json), in German and English and in
   plain words. The web interface and the apps show it. Nothing about servers, settings or repairs nobody noticed.
4. **An update never breaks an installation.** Settings, addresses and stored data keep working. If a setting gets another
   name, the old one goes on working. A new app also works with the server version before it, including signing in.
5. **Security problems are fixed first and explained afterwards.** No details in issues, branches or commit messages before the release.
6. **Releases do not change.** A mistake is corrected with a new version.
7. **Nothing private goes into the repository**: no passwords, keys, addresses of homes or recordings. That includes tests and commit messages.

## Making a release

1. Set `MARKETING_VERSION` in `apple/project.yml` if there are new apps, and write the section in `CHANGELOG.md`
   and the entry in `internal/news/news.json`, with the date of the release. A test compares the two.
2. Start the workflow "Release" by hand. It builds and tries everything without publishing.
3. Install that version from scratch, and try the new app with the server version before it.
4. Push the tag, such as `v0.21.0`. That publishes the image and the release.
