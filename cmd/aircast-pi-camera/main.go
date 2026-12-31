package main

import (
	"github.com/aircast-one/aircast-pi-camera/internal/api"
	"github.com/aircast-one/aircast-pi-camera/picamera"
)

func main() { api.Main("pi-camera", picamera.Run) }
