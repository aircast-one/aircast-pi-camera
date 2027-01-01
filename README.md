# aircast-pi-camera

Live video from a camera on the Raspberry Pi's ribbon cable, in [Aircast](https://aircast.one/?utm_source=github&utm_medium=readme&utm_campaign=aircast-pi-camera). Aircast is free software for the companion computer of a drone: live video and telemetry over 4G, 5G or Wi-Fi, in your own ground station.

![The Raspberry Pi camera page: resolution, frame rate, bitrate and how the picture is turned, each a row of choices](screenshot.png)

No Aircast drone yet? Flash one SD card for the Raspberry Pi on your drone. **[Get the free setup guide →](https://aircast.one/docs/start/what-you-need?utm_source=github&utm_medium=readme&utm_campaign=aircast-pi-camera)**

- Finds the camera and adds it to Aircast as `csi`. A second one, on a Raspberry Pi 5, becomes `csi-2`.
- Change the resolution, frame rate and bitrate, and turn the picture when the camera is mounted upside down.
- Installs the camera tools it needs, `rpicam-apps-encoder`.
- When there is no video, its page says why.

Tested on a Raspberry Pi Zero 2 W with an OV5647 camera. Other cameras, and a Raspberry Pi 5, have not been tried yet.

## Delay

The extension passes each picture on as soon as it is encoded. It takes plain H.264 from `rpicam-vid`, which reports the time of a picture right after writing it, so the end of a picture is known without waiting for the next one. Then it packs the picture as MPEG-TS and hands it to Aircast.

`rpicam-vid` can make MPEG-TS itself, but on the Raspberry Pi's hardware encoder that holds every picture until the next one is taken, about 18 ms more at 30 fps.

It also picks the sensor mode. Left alone, `rpicam-vid` can read the sensor in a slower mode than it needs to. The extension names the fastest mode that is large enough, unless that mode would show less of the scene than another one.

Measured on a Raspberry Pi Zero 2 W with an OV5647 camera and a dark picture, from the start of the sensor's readout until the encoded picture came through a socket, 720p at 30 fps:

| | Typical | 99% within |
| --- | --- | --- |
| `rpicam-vid` alone, the 1920 × 1080 sensor mode it picks | 69 ms | 70 ms |
| `rpicam-vid` alone, the 1296 × 972 sensor mode | 54 ms | 57 ms |
| The whole extension, which picks 1296 × 972 | 54 ms | 57 ms |

Exposure, the network and the viewer come on top.

## API

On the device at `/api/v1/extensions/@aircast/pi-camera/`:

| Route | Answers |
| --- | --- |
| `GET /cameras` | The cameras, whether they give video, and their settings |
| `PUT /cameras/{camera}` | Change the picture. The camera restarts |
| `POST /cameras/{camera}/add` | Add a camera to Aircast again after it was removed there |
| `GET /cameras/{camera}/video` | The video as MPEG-TS, for Aircast. A new reader takes it from the one before |
| `GET /page` | What aircastd draws |

## Development

```sh
just test      # unit tests and lint
just package   # build dist/ for both kinds of boards and check it as the store does
```

## Release

It goes to the Aircast store as `@aircast/pi-camera`, sent the way any author sends theirs, with [aircast-cli](https://github.com/aircast-one/aircast-cli).

1. Raise `version` in `extension.json` and merge it.
2. Tag that commit `v` and the version, like `v0.1.0`. The release workflow publishes it.

The workflow needs the secret `AIRCAST_TOKEN`, made with `aircast-cli token github`. The variable `AIRCAST_API_URL` picks another store, like the one for development.
