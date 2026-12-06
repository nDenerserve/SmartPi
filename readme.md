# SmartPi Energy Monitor 

[![CircleCI](https://circleci.com/gh/nDenerserve/SmartPi.svg?style=svg)](https://circleci.com/gh/nDenerserve/SmartPi)

[SmartPi open source](https://enerserve.eu/products/smartpi/).

The development of the graphical user interface is outsourced and is carried out in the project [SmartPi-GUI](https://github.com/nDenerserve/SmartPi-GUI).
![Dashboard](https://github.com/nDenerserve/SmartPi/blob/master/img/dashboard.jpg?raw=true)

## Forum
https://forum.enerserve.eu (work in progress)

## Installation
The easiest way is to download a prebuild image.
Further information under: https://www.enerserve.eu/service.html

Download Raspbian Bookworm Lite (64bit) (the big bullsyeye should also work) from https://www.raspberrypi.com/software/ and copy it on your SD card. The easiest way is to use the Raspbbery Pi Imager.

Create a user with the name smartpi and a password of your choice. We use the password smart4pi here. During installation, please use the password you have chosen and replace smart4pi with the one you have chosen.

##### Install InfluxDB 2

    wget -q https://repos.influxdata.com/influxdata-archive_compat.key

    echo '393e8779c89ac8d958f81f942f9ad7fb82a25e133faddaf92e15b16e6ac9ce4c influxdata-archive_compat.key' | sha256sum -c && cat influxdata-archive_compat.key | gpg --dearmor | sudo tee /etc/apt/trusted.gpg.d/influxdata-archive_compat.gpg > /dev/null

    echo 'deb [signed-by=/etc/apt/trusted.gpg.d/influxdata-archive_compat.gpg] https://repos.influxdata.com/debian stable main' | sudo tee /etc/apt/sources.list.d/influxdata.list

    sudo apt update && sudo apt install influxdb2
    sudo systemctl start influxdb

Check if influxdb is running

    sudo systemctl status influxdb

###### Create InfluxDB user and tables
Go to http://<<ip-address of smartpi>>:8086
![Login Screen](https://github.com/nDenerserve/SmartPi/blob/master/img/influx01.jpg?raw=true)

Create user with name smartpi and password smart4pi. Use **smartpi** for Initial Organization Name and **meteringdata** for Initial Bucket Name
![Login Screen](https://github.com/nDenerserve/SmartPi/blob/master/img/influx02.jpg?raw=true)

Login and add an addition Bucket called **fastmeasurement**
![Login Screen](https://github.com/nDenerserve/SmartPi/blob/master/img/influx03.jpg?raw=true)

Create an API-Key and save it for later use. You have to adde the API-Key later in the SmartPiconfiguration
![Login Screen](https://github.com/nDenerserve/SmartPi/blob/master/img/influx04.jpg?raw=true)

##### Update packet list and update packages
    
    wget -q -O - https://packages.grafana.com/gpg.key | gpg --dearmor | sudo tee -a /etc/apt/trusted.gpg.d/grafana-archive_compat.gpg && clear
    echo "deb https://packages.grafana.com/oss/deb stable main" | sudo tee -a /etc/apt/sources.list.d/grafana.list

    sudo apt update
    sudo apt upgrade


##### Install additional packages

    sudo apt-get install -y grafana sqlite3 libpam0g i2c-tools watchdog
    sudo systemctl start grafana-server

Check if grafana is running

    sudo systemctl status grafana-server


##### Install nodered

    bash <(curl -sL https://raw.githubusercontent.com/node-red/linux-installers/master/deb/update-nodejs-and-nodered)

    sudo systemctl enable nodered
    sudo systemctl start nodered


##### Create tmpfs in /etc/fstab

    echo "tmpfs /var/tmp/smartpi tmpfs nodev,nosuid,size=20M 0 0" | sudo tee -a /etc/fstab
    
For secure 24/7 operation, we recommend that you also create a tmpf for the log and tmp files.

    echo "tmpfs /var/log tmpfs defaults,noatime,mode=1777,size=50M 0 0" | sudo tee -a /etc/fstab
    echo "tmpfs /var/tmp tmpfs defaults,noatime,mode=1777,size=30M 0 0" | sudo tee -a /etc/fstab
    echo "tmpfs /tmp tmpfs defaults,noatime,mode=1777,size=20M 0 0" | sudo tee -a /etc/fstab
    
> [!IMPORTANT]
> If you want to compile yourself, increase the value for tmp temporary to 200M.
> Temporarily increase the memory with the following command:
> sudo mount -o remount,size=200m /tmp

> [!WARNING]
> If you want to update the system, you will need more space for /var/tmp.
> Temporarily increase the memory with the following command:
> sudo mount -o remount,size=200m /var/tmp
>
> The web UI's "Update" tab does this automatically around every install/
> upgrade job it starts (and shrinks /var/tmp back down again afterwards),
> so this manual step is only needed for updates run by hand at the shell.
    

##### Optimize the logfile (for bullseye):

    sudo nano /etc/logrotate.d/rsyslog

And add size 10M and change from weekly to daily.
The file looks like:
                                                                                                                                                                                                                                                
    /var/log/syslog
    /var/log/mail.info
    /var/log/mail.warn
    /var/log/mail.err
    /var/log/mail.log
    /var/log/daemon.log
    /var/log/kern.log
    /var/log/auth.log
    /var/log/user.log
    /var/log/lpr.log
    /var/log/cron.log
    /var/log/debug
    /var/log/messages
    {
            rotate 4
            size 10M
            daily
            missingok
            notifempty
            compress
            delaycompress
            sharedscripts
            postrotate
                    /usr/lib/rsyslog/rsyslog-rotate
            endscript
    }

##### Optimize the logfile (for bookworm):

    sudo nano /etc/logrotate.conf
    
The file should be looks like this:
   
    daily
    rotate 7
    create
    #dateext
    compress
    include /etc/logrotate.d


##### Add rescue IP

    sudo nano /etc/dhcpcd.enter-hook
    
Insert the following content:
                                                                                                      
    # File /etc/dhcpcd.enter-hook
    # Assign an IP alias to the eth0 interface.
    if [ "$interface" = "eth0" ]; then
        case $reason in
            PREINIT)
                # Other reasons are: NOCARRIER|CARRIER|BOUND
                /usr/sbin/ip addr add 169.254.3.10/16 dev eth0 label eth0:0 || true
                ;;
        esac
    fi


##### Reboot
    
    sudo reboot
    

    
##### Enable i2c kernel module

By default, the I2C bus is disabled on the raspberry Pi. It must be activated for the operation of the SmartPi.
There are 2 ways to activate tccce I2C bus.

1. With the help of raspi-config:

    sudo raspi-config

Select 3 Interface Options --> I5 I2C --> Yes

2. Manually:

`i2c-dev` is required for communicating with the SmartPi.

To check to see if the module is loaded:

    sudo lsmod | grep i2c

This should return something like this:

    i2c_dev                20480  0
    i2c_bcm2835            16384  0


If the module is not listed, activate i2c via 
sudo raspi-config or add it in following way to the system: 

    echo 'i2c-dev' | sudo tee -a /etc/modules
    sudo modprobe 'i2c-dev'

##### Test if i2c is correctly enabled:

    i2cdetect -l

The output should list your I2C channel. "i2c-1" in my case.

    i2c-1   i2c             20804000.i2c                            I2C adapter

##### Scan I2C bus for connected devices
Channel 1 in my case

    i2cdetect -y 1

In case of an SmartPi connected to an RPI3, the output should look like this:

         0  1  2  3  4  5  6  7  8  9  a  b  c  d  e  f
    00:          -- -- -- -- -- -- -- -- -- -- -- -- --
    10: -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- --
    20: -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- --
    30: -- -- -- -- -- -- -- -- 38 -- -- -- -- -- -- --
    40: -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- --
    50: -- 51 -- -- -- -- -- -- -- -- -- -- -- -- -- --
    60: -- -- -- -- -- -- -- -- -- -- -- -- -- -- -- --
    70: -- -- -- -- -- -- -- --
    
    
##### Activate Hardware RTC

You can add support for the RTC by adding a device tree overlay. Run

    sudo nano /boot/config.txt
    
to edit the pi configuration and add the RTC chip of the SmartPi

    dtoverlay=i2c-rtc,pcf8523
    
to the end of the file.

    sudo reboot
    
Disable the "fake hwclock" which interferes with the 'real' hwclock

    sudo apt-get -y remove fake-hwclock
    sudo update-rc.d -f fake-hwclock remove
    sudo systemctl disable fake-hwclock
Run

    sudo nano /lib/udev/hwclock-set 
    
and comment out these three lines:

    #if [ -e /run/systemd/system ] ; then
    # exit 0
    #fi

And also comment out:

    #/sbin/hwclock --rtc=$dev --systz
    #/sbin/hwclock --rtc=$dev --hctosys

Use
    
    sudo hwclock -w
    
to write the time to the RTC and

    sudo hwclock -r

to read the time from the RTC.

##### If you would like to use our RS485- or Lora-Module:
Open

    sudo nano /boot/config.txt
and add:

    dtoverlay=sc16is752-i2c,int_pin=24,addr=0x4D,xtal=14745600

    

##### Remove old go version

    sudo apt-get remove golang
    sudo apt-get autoremove


##### Install go

Download the archive and extract it into /usr/local, creating a Go tree in /usr/local/go.

Go version 1.24.0 or newer is supported. You may need to adapt the filename according to latest version.

    cd /usr/local

    sudo wget https://go.dev/dl/go1.25.1.linux-arm64.tar.gz
    sudo tar -xvzf go1.25.1.linux-arm64.tar.gz
    sudo rm go1.25.1.linux-arm64.tar.gz
    echo 'PATH="/usr/local/go/bin:${PATH}"' | sudo tee -a /etc/profile

In order for the `${PATH}` to be updated, you will need to logout.

##### Install libpam0g-dev
    sudo apt install libpam0g-dev

##### Building source

> [!WARNING]
> Please make sure that there is enough space on the tmpfs file system. 200MB is sufficient.
> Temporarily this is possible with the following command:
> sudo mount -o remount,size=200m /tmp

    cd ~
    git clone github.com:nDenerserve/SmartPi.git
    cd ~/SmartPi/src
    make

> [!NOTE]
> Executables files are located in the bin directory under the SmartPi directory.

Copy the executables to /usr/local/bin and make them executable:

    cd /usr/local/bin
    sudo chmod a+x smartpi*

> [!TIP]
> If you want to run the SmartPi services as system services, you can copy the files from the Github directory /etc/systemd/system/ into the corresponding directory on the SmartPi, make them executable and adapt them if necessary. 
> The corresponding services can be started with sudo systemctl enable/start/stop/disable [name of the service to be executed]

Also copy the sudoers rules and the FTP-upload cronjob:

    sudo rm -f /etc/sudoers.d/smartpi-users /etc/sudoers.d/smartpi-cron /etc/sudoers.d/smartpi-update
    sudo cp etc/sudoers.d/smartpi /etc/sudoers.d/smartpi
    sudo chmod 440 /etc/sudoers.d/smartpi
    sudo visudo -c -f /etc/sudoers.d/smartpi
    sudo cp etc/cron.d/smartpi /etc/cron.d/smartpi
    sudo chmod 640 /etc/smartpi /etc/smartpiAC /etc/smartpiModules

etc/sudoers.d/smartpi only lets the smartpi user run smartpiserver itself as
root, in its two root modes: `--pam-check` (login password check) and
`--root-helper` (create a user, set the password of a regular account, the
FTP upload line of /etc/cron.d/smartpi, apt-get update and package
installs/upgrades for the "Update" tab). Every argument is checked there -
see src/smartpi/roothelper. The cron file ships commented out; the web UI
uncomments it once FTP upload is enabled.

smartpiserver creates its own random signing key for login tokens
(`[webserver] appkey`) on its first start; logins are valid for
`[webserver] session_hours` (default 24).

##### Add Api-Key to config-file

Add the saved API-Key into the /etc/smartpi
    influxapitoken      = <API-Key>
![Login Screen](https://github.com/nDenerserve/SmartPi/blob/master/img/influx06.jpg?raw=true)


Or you can add it later via webgui:
![Login Screen](https://github.com/nDenerserve/SmartPi/blob/master/img/influx05.jpg?raw=true)

## Change Log

### 11/28/11/16
 * Added MQTT Client
 * producecounter and consumecounter files make use of Databasedir -> co-located to rrd database
 * fixed "}" compilation issue
 * Added this readme.md

### 02/10/17
 * changed from rrdtool to sqlite3
 * added csv-export
 * changed from Bootstrap to Angular Material
 * change datelayout in API to RFC3339
 * fixed errors in datehandling
 * added week consumption

 ### 05/24/22
 * added Influxdb-support
 * added calibration possibilities
 * added modbus-server
 
 ### 02/14/23
 * changed to InfluxDB2
 * added support for nD-enerserve Digital-Out-Module (https://shop.enerserve.eu/e.digital-OUT/100054)
 * removed support for UMTS-Sticks

 ### 06/19/23
 * added support for SMA energy meter (test)
 * SmartPi can replace the SMA energy meter

 ### 05/12/25
 * new GUI
 * GUI use only influxDB
 * new project structure
 * removed support for sqlite
 * tool to converting data from sqlite to influxDB
 * split config file in two seperate files

 ### 09/04/26
 * added module (analog input 4-20mA / 0-10V, 4 channels)
 * added module (4-20mA output)
 * added module (digital out, 4 channels)
 * added SmartPi Cloud
 * added I2C bus scan endpoint
 * added revocable, scoped device tokens for the API
 * added configurable MQTT/SmartPicloud publish interval (default 60s) with readout aggregation
 * added LiveTotalPower to the API
 * added rogowski coil voltage option
 * allowed a direct hex address for the digital-out module endpoint
 * fixed errors in current transformer power correction factor calculation (issue #271)
 * fixed SmartPicloud MQTT topic and config file handling issues
 * added root and smartpi as default users for digitalout, analogout420ma, etemperature
 * new website build with updated views and assets

 ### 09/07/26
 * added a self-update API: upload a smartpi .deb to have it installed, backed by an async job status endpoint since installing smartpi itself can restart the webserver mid-request
 * added an apt API to search, install and upgrade packages from the repositories already configured on the device
 * requires the new etc/sudoers.d/smartpi-update rule (grants the smartpi user passwordless apt-get/systemd-run/systemctl)
 * the .deb upload staging directory now defaults to /var/smartpi/update-uploads (not a tmpfs) and is configurable via [update] staging_dir in /etc/smartpi

 ### 09/17/26
 * added a settings "Users" tab/API: list local accounts, create a new one, change a password
 * requires the new etc/sudoers.d/smartpi-users rule (grants the smartpi user passwordless useradd/chpasswd)
 * added an upload schedule to the settings "FTP" tab: hourly, or up to 12 fixed times a day
 * the FTP tab now keeps /etc/cron.d/smartpi's smartpiftpupload line in sync on every settings save - commented out while FTP upload is off, an active schedule while it's on
 * requires the new etc/sudoers.d/smartpi-cron rule (grants the smartpi user passwordless `tee` of that one file) and a copy of etc/cron.d/smartpi (ships commented out, same as before)
 * fixed Login: any account other than "smartpi" (e.g. one created via the new "Users" tab) could never log in, since PAM's unix_chkpwd refuses to check another account's password for a non-root caller - Login now re-execs smartpiserver as root via `sudo smartpiserver --pam-check` (username/password over stdin) to do that check, see etc/sudoers.d/smartpi-users' second rule
 * fixed Login: a wrong password (for any account) crashed the request instead of returning 401 - models.Error.Error() was an unimplemented stub that always panicked

 ### 10/09/26 (security)
 * fixed Login: a user name with line breaks ran shell commands as the smartpi user (and so as root) - the groups are read without a shell now, and login names must be plain Linux account names
 * the config read API no longer returns passwords, tokens and the signing key (masked as `********`; sending the mask back keeps the stored value); the config save no longer prints the whole config (with passwords) to the journal
 * the public chart/progress/CSV endpoints check `value`/`aggregate` before they are used in the InfluxDB query (they were put into the Flux query as they were)
 * every device gets its own random signing key for login tokens (the shipped default key is public); login tokens expire after `[webserver] session_hours` (default 24) - everyone has to log in again once after the update
 * /etc/smartpi, /etc/smartpiAC and /etc/smartpiModules are written with mode 0640 and without the fixed /tmp files
 * replaced the sudo rules for apt-get, systemd-run, systemctl, useradd, chpasswd and tee (each of them a root shell with free arguments) by etc/sudoers.d/smartpi: only `smartpiserver --pam-check` and `smartpiserver --root-helper`, which checks every argument (src/smartpi/roothelper)
 * new website build (passwords masked in the settings, login token no longer printed to the browser console)

 ### 11/04/26
 * added module (0-10V output, MCP4728, 4 channels): `GET /api/v1/module/analogout010v/{address}` reads all channels back from the DAC, `PUT /api/v1/module/analogout010v/{address}/{channel}/{voltage}` sets one channel, `PUT /api/v1/module/analogout010v/{address}` with `{"voltages": [1.5, null, 10, 0]}` sets several at once; `persist=true` (query parameter or JSON field) also stores the value in the DAC's EEPROM as power-up default
 * the module uses the device-token scope `analogout` and the allowlist `[analogout010v] allowed_user` in /etc/smartpiModules (default root,smartpi)
 * fixed /etc/smartpiModules: a missing or empty `allowed_user` (digitalout, analogout420ma, analogin, etemperature) locked every user out instead of falling back to root,smartpi; same for the LoRaWAN `shared_files_path`/`shared_files_elements` defaults; entries are trimmed now
 * fixed /etc/smartpi: the `ftp_sendtimes` default was never applied (space- instead of comma-separated) and more than 24 entries crashed the config read
 * new website build; the "create token", "create user" and "add address" controls are labelled buttons now instead of a filter-coloured "+" icon, which stayed invisible (white) in some browsers
 * fixed Dashboard: the info card read the live data before the first response arrived (console error "Cannot read properties of null"); removed debug console output of the live data
 * 0-10V output module: channels 1-4 are the outputs as labelled on the board (left to right); the board routes them to the DAC swapped in pairs (B, A, D, C, measured on hardware), the status shows the DAC channel as `dacchannel`
 * 0-10V output module: per-output calibration (gain and offset, from two measurements per output) per module address in /etc/smartpiModules `[analogout010v] calibration_<address>`, set via the admin-only `GET/PUT/DELETE /api/v1/module/analogout010v/{address}/calibration`; the status reports `calibrated` per output
 * settings "Module" tab: calibration assistant for the 0-10V output module - per output set 1 V and 9 V, enter the measured voltages, gain/offset are fitted (from the DAC codes actually set, so recalibrating over an existing calibration works) and stored; delete calibration, all outputs to 0 V
 * I2C scan: 0x60-0x63 is reported as MCP4725/MCP4728 (4-20mA or 0-10V output), 0x64-0x67 as MCP4728
 * fixed the update upload: every uploaded .deb stayed behind as a ~40 MB multipart temp file in /tmp (a 200 MB tmpfs on Raspberry Pi OS) until /tmp was full and uploads failed with "too large or malformed"; the upload is now streamed straight into the staging directory

 ### 12/04/26
 * added `calibrationfactorP_1..3` to /etc/smartpiAC: scales the active power (and with it the power factor and the energy) on top of `calibrationfactorI` x `calibrationfactorU`, e.g. for the phase error of the CT, which lowers the active power without showing in the RMS current and voltage; apparent and reactive power still follow `calibrationfactorI` x `calibrationfactorU` only
 * added `calibrationfactorE_1..3` to /etc/smartpiAC: scales the energy - the consumption, production and balanced counters integrated from the active power and the energy register - on top of the calibrated active power, e.g. to match the counters of a billing meter
 * added `calibrationoffsetPhi_1..3` to /etc/smartpiAC: the phase error of the CT in degrees (voltage as reference, negative if the current leads), compensated in the ADE7878's APHCAL/BPHCAL/CPHCAL registers (range -6.732 to +1.107 degrees at 50 Hz); unlike a factor this corrects the active and reactive power at every power factor, also for capacitive loads and in both directions of the power flow. A change takes effect while measuring, without a restart
 * added `calibrationoffsetI_1..4` to /etc/smartpiAC: the RMS offset of the current measurement in amperes. Noise of the CT and the converter adds to the current in quadrature and lets small currents read high (with 0.14 A by 1 % at 1 A, by 0.01 % at 10 A); the current is read as sqrt(I^2 - offset^2) after `calibrationfactorI`, 0 below the offset. Power and energy come from the power registers and are not affected
 * the factors default to 1 and the phase and current offsets to 0, so existing installations measure as before; a calibration factor (I, U, P or E) that is not a positive number now falls back to 1 with a warning instead of zeroing the readings
 * the calibration factors are read into new maps that are assigned at once, so the reload of /etc/smartpiAC while measuring no longer scales a sample by 0

 ### 12/06/26
 * added `calibrationoffsetP_1..3` to /etc/smartpiAC: an offset of the active power in watts, added to the active power of the phase (positive if the SmartPi reads too low). The ADE7878 adds it in its AWATTOS/BWATTOS/CWATTOS registers, so the energy register and the counters include it as well. Unlike `calibrationfactorP` it shifts the power by the same amount at every load and in both directions of the power flow, as crosstalk between the channels does; it shows at small loads (2 W are 1 % at 200 W) and around 0 W, e.g. with PV. The value is in watts after the calibration factors, so a changed factor needs no new offset. A change takes effect while measuring, without a restart; it defaults to 0
