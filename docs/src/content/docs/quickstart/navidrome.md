---
title: Navidrome Quickstart
description: How to set up TuneTrail to work with your Navidrome instance.
---

## Configure TuneTrail

This quickstart assumes you are using Docker compose. Below is an example file, adjusted from the actual file I use personally.

```yaml title="compose.yaml"
services:
  tunetrail:
    image: ghcr.io/ebrgr/tunetrail:latest
    container_name: tunetrail
    environment:
      - TUNETRAIL_DEFAULT_PASSWORD=${TUNETRAIL_ADMIN_PASSWORD:?Set TUNETRAIL_ADMIN_PASSWORD before starting}
      - TUNETRAIL_SUBSONIC_URL=https://navidrome.mydomain.com # the url to your navidrome instance
      - TUNETRAIL_SUBSONIC_PARAMS=u=<navidrome_username>&t=<navidrome_token>&s=<navidrome_salt>
      - TUNETRAIL_DEFAULT_THEME=black # i like this theme, use whatever you want
    ports:
      - "127.0.0.1:4110:4110"
    volumes:
      - ./tunetrail:/etc/tunetrail
    restart: unless-stopped
```

Set `TUNETRAIL_ADMIN_PASSWORD` in the deployment environment before starting.

### How do I get the Subsonic params?

The easiest way is the generator in TuneTrail. Sign in as the administrator, open **Server configuration** (`/admin/settings`),
enter your Navidrome address in **Subsonic URL** and press **Generate Navidrome credentials** next to **Subsonic parameters**.
Enter the Navidrome username and password and press **Generate parameters**, or **Test connection** to check them first.

The password is used only in your browser to calculate the token (`md5(password + salt)`). It is never saved and is never sent
to TuneTrail. What you save is the token (`t`) and the salt (`s`): anyone who has them can use Navidrome as that user until the
password changes, so prefer a dedicated user without administrator rights. The generator needs JavaScript and is not offered
when `TUNETRAIL_SUBSONIC_PARAMS` is set by an environment variable.

You can also get the parameters by hand: sign into Navidrome, press F12 to get to the developer options and navigate to the
**Network** tab. Find a `getCoverArt` request (there should be a lot on the home page) and look for the part of the URL that
looks like `u=<username>&t=<random_string>&s=<small_random_string>`. This is what you need to copy and provide to TuneTrail.
:::note
If you don't want to use Navidrome to provide images to TuneTrail, you can skip the `TUNETRAIL_SUBSONIC_URL` and `TUNETRAIL_SUBSONIC_PARAMS`
variables entirely.
:::

## Configure Navidrome

You have to provide Navidrome with the environment variables `ND_LISTENBRAINZ_ENABLED=true` and
`ND_LISTENBRAINZ_BASEURL=<your_tunetrail_url>/apis/listenbrainz/1`. The place where you edit these environment variables will change
depending on how you have chosen to deploy Navidrome.

## Enable ListenBrainz in Navidrome

In Navidrome, click on **Settings** in the top right, then click **Personal**.

Here, you will see that **Scrobble to ListenBrainz** is turned off. Flip that switch on.
![navidrome listenbrainz switch screenshot](../../../assets/navidrome_lbz_switch.png)

When you flip it on, Navidrome will prompt you for a ListenBrainz token. In TuneTrail, open
**Settings → Administration**, sign in as the administrator and select the matching
person in **Manage profile**. Copy a key from that profile's **API keys** section.
Each Navidrome user must use a key for their own TuneTrail profile; a shared key combines
those submissions into one history. See [Listening profiles](/guides/profiles).

After hitting **Save** in Navidrome, your listen activity will start being sent to TuneTrail as you listen to tracks.

Happy scrobbling!
