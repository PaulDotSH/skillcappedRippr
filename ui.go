package main

import (
	"bytes"
	"errors"
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var a fyne.App
var w fyne.Window
var ripEntry *widget.Entry
var ripButton *widget.Button
var progressBar *widget.ProgressBarInfinite
var infoLabel *widget.Label

func init() {
	a = app.NewWithID("fun.fk.corps")
	w = a.NewWindow("Skillcapped Ripper")
	//Rip Entry
	ripEntry = widget.NewMultiLineEntry()
	ripEntry.PlaceHolder = "Put your urls here"

	//Rip Button
	ripButton = widget.NewButton("RIP!", RipQueue)
	//Progress bar
	progressBar = widget.NewProgressBarInfinite()
	progressBar.Stop()
	//Label init
	infoLabel = widget.NewLabel("Here will appear info about the rippin'")
	w.Resize(fyne.Size{800, 600})

	border := container.NewBorder(
		infoLabel,
		container.NewVBox(progressBar, ripButton),
		nil,
		nil,
		ripEntry,
		//widget.NewLabel("Border Container")
	)

	os.Mkdir("tmp", os.FileMode(0755))
	w.SetContent(border)
}

var (
	RipSize         int
	CurrentlyRippin int
	RipVideoID      string
	CurrentPartID   string
)

func UpdateRipInfo() {
	setInfo(fmt.Sprintf("Ripping video %v/%v with ID: %v\nPart %v/???", CurrentlyRippin, RipSize, RipVideoID, CurrentPartID))
}

// setInfo updates the info label from any goroutine (Fyne requires UI
// changes to happen on the main thread).
func setInfo(text string) {
	fyne.Do(func() { infoLabel.SetText(text) })
}

func exit() {
	os.Exit(0)
}

func RipQueue() {
	if !isFFMPEGInstalled() {
		b := dialog.NewError(errors.New("ffmpeg is not detected\nIf you are on windows it might not be added to PATH"), w)
		b.SetOnClosed(exit)
		b.Show()
		return
	}

	progressBar.Start()
	ripButton.Disable()
	urls := strings.Split(ripEntry.Text, "\n")
	// Button callbacks run on the main thread, so rip in the background to
	// keep the UI responsive.
	go func() {
		RipSize = len(urls)
		CurrentlyRippin = 0
		for _, url := range urls {
			RipVideoID = GetVideoIDfromURL(url)
			CurrentlyRippin++
			Rip(RipVideoID)
			UpdateRipInfo()
		}
		fyne.Do(func() {
			infoLabel.SetText("RIPPIN' DONE!")
			progressBar.Stop()
			ripEntry.SetText("DONE!")
			ripButton.Enable()
		})
	}()
}

const (
	strLength = 5
)

func Rip(vidID string) {
	var parts []string

	for i := 0; i < int(math.Pow10(strLength)); i++ {
		CurrentPartID = fmt.Sprintf("%05d", i)
		UpdateRipInfo()

		partPath := filepath.Join("tmp", CurrentPartID+".ts")
		status, err := DownloadFile(partPath, fmt.Sprintf("https://d13z5uuzt1wkbz.cloudfront.net/%v/HIDDEN4500-%v.ts", vidID, CurrentPartID))
		if err != nil {
			log.Fatalln("Error on downloading video, error", err.Error())
		}
		if status != 200 {
			os.Remove(partPath)
			if i == 0 {
				// Part 00000 may not exist on some videos; skip to 00001
				continue
			}
			break
		}

		abs, _ := filepath.Abs(partPath)
		parts = append(parts, abs)
	}

	// Binary-concatenate all TS segments into one file so ffmpeg sees a
	// continuous stream (avoids PTS discontinuities from the concat demuxer).
	catPath, _ := filepath.Abs(filepath.Join("tmp", "concat.ts"))
	catFile, err := os.Create(catPath)
	if err != nil {
		log.Fatalln("Error creating concat file:", err)
	}
	for _, p := range parts {
		f, err := os.Open(p)
		if err != nil {
			log.Printf("Warning: cannot open part %v: %v", p, err)
			continue
		}
		io.Copy(catFile, f)
		f.Close()
	}
	catFile.Close()

	setInfo("Converting video to mp4")
	convertTs(catPath, fmt.Sprintf("video_%v.mp4", vidID))
}

func isFFMPEGInstalled() bool {
	proc := exec.Command("ffmpeg", "-version")
	var outb bytes.Buffer
	proc.Stdout = &outb
	err := proc.Run()
	if err != nil {
		return false
	}
	if strings.Contains(outb.String(), "ffmpeg version") {
		return true
	}
	return false
}

func convertTs(tsPath, outputPath string) {
	// -bsf:a aac_adtstoasc converts AAC ADTS framing (native in TS) to raw AAC
	// required by the MP4 container; without it audio stutters in many players.
	proc := exec.Command("ffmpeg", "-y", "-i", tsPath, "-c", "copy", "-bsf:a", "aac_adtstoasc", outputPath)
	var outb, errb bytes.Buffer
	proc.Stdout = &outb
	proc.Stderr = &errb
	err := proc.Run()

	if err != nil {
		fmt.Println(outb.String(), errb.String())
		log.Fatalln("Error with ffmpeg", err)
	}

	os.RemoveAll("tmp")
	os.MkdirAll("tmp", os.FileMode(0755))
}

func DownloadFile(filepath string, url string) (int, error) {
	// Get the data
	resp, err := http.Get(url)
	if err != nil {
		return -1, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return resp.StatusCode, nil
	}
	// Create the file
	out, err := os.Create(filepath)
	if err != nil {
		return -1, err
	}
	defer out.Close()

	// Write the body to file
	_, err = io.Copy(out, resp.Body)
	return resp.StatusCode, err
}

func GetVideoIDfromURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err == nil && u.Host != "" {
		// Use only the path, ignoring query string and fragment (?collection=... etc.)
		segments := strings.Split(strings.TrimSuffix(u.Path, "/"), "/")
		var parts []string
		for _, s := range segments {
			if s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) >= 2 {
			return parts[len(parts)-2]
		}
	}
	// Fallback: naive split
	ret := strings.Split(rawURL, "/")
	if len(ret) >= 2 {
		return ret[len(ret)-2]
	}
	return ""
}

func main() {
	w.ShowAndRun()
}
