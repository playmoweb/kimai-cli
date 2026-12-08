package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/playmoweb/kimai-cli/internal/auth"
	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
)

func (a *app) identity() error {
	info := struct {
		URL    string     `json:"url"`
		Source string     `json:"source"`
		User   kimai.User `json:"user"`
	}{a.creds.URL, a.creds.Source, a.user}
	return a.emit(info, fmt.Sprintf("%s · %s (#%d) · %s · %s", a.creds.URL, output.Clean(a.user.Username), a.user.ID, a.user.Timezone, a.creds.Source))
}

func (a *app) registerAuth(root *cobra.Command) {
	parent := &cobra.Command{Use: "auth", Short: "Gérer la connexion personnelle"}
	var address string
	login := &cobra.Command{Use: "login", Short: "Enregistrer un jeton dans le trousseau", Args: cobra.NoArgs, Example: "  kimai auth login --url https://kimai.example.com", RunE: func(cmd *cobra.Command, _ []string) error {
		if auth.EnvironmentOverridesKeyring() {
			return output.Fail("authentication", "Les variables d’environnement ont priorité sur le trousseau.", "Retirez KIMAI_URL et KIMAI_TOKEN de l’environnement avant de lancer kimai auth login.")
		}
		if !a.interactive() {
			return output.Fail("authentication", "La connexion avec saisie masquée exige un terminal.", "Définissez KIMAI_URL et KIMAI_TOKEN dans l’environnement du processus.")
		}
		if address == "" {
			fmt.Fprint(a.diagnostics, "Adresse HTTPS de Kimai : ")
			s, err := bufio.NewReader(a.in).ReadString('\n')
			if err != nil {
				return err
			}
			address = strings.TrimSpace(s)
		}
		base, err := auth.ValidateURL(address)
		if err != nil {
			return err
		}
		f, ok := a.in.(*os.File)
		if !ok {
			return fmt.Errorf("terminal indisponible")
		}
		fmt.Fprint(a.diagnostics, "Jeton API (saisie masquée) : ")
		secret, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(a.diagnostics)
		if err != nil || len(secret) == 0 {
			return fmt.Errorf("saisie du jeton impossible")
		}
		token := string(secret)
		user, err := kimai.New(base, token, a.transport).Me(a.ctx)
		if err != nil {
			return err
		}
		if err = auth.Save(base, token); err != nil {
			return output.Fail("authentication", err.Error(), "Utilisez KIMAI_URL et KIMAI_TOKEN si le trousseau est indisponible.")
		}
		a.creds = auth.Credentials{URL: base, Source: "keyring"}
		a.user = user
		return a.identity()
	}}
	login.Flags().StringVar(&address, "url", "", "adresse HTTPS de l’instance")
	parent.AddCommand(login, &cobra.Command{Use: "status", Short: "Vérifier l’identité et la source du jeton", Args: cobra.NoArgs, RunE: a.online(func(*cobra.Command, []string) error { return a.identity() })},
		&cobra.Command{Use: "logout", Short: "Supprimer la connexion locale du trousseau", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
			if err := auth.Logout(); err != nil {
				return output.Fail("authentication", err.Error(), "Vérifiez l’accès au trousseau.")
			}
			return a.emit(map[string]bool{"local_credentials_removed": true}, "Connexion locale supprimée. Les variables d’environnement restent inchangées.")
		}})
	root.AddCommand(parent)
}
