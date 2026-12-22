package services

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
)

// Mail limits mirror the upstream IMAP/SMTP integration (see
// spec/mail-imap-decision.md).
const (
	MailDefaultFolder         = "INBOX"
	MailDefaultSearchLimit    = 20
	MailMaxSearchLimit        = 100
	MailMessageFetchByteLimit = 5 << 20
	// MailAttachmentDownloadByteLimit is the decoded attachment ceiling. It
	// matches the transit file store so a downloaded attachment can always be
	// stored (see FileService.contract.MaxFileBytes).
	MailAttachmentDownloadByteLimit = contract.MaxFileBytes
	// MailAttachmentWireByteLimit bounds one raw IMAP literal while
	// downloading an attachment: base64 expands content by 4/3, and the
	// message-sized allowance covers the MIME header.
	MailAttachmentWireByteLimit = 4*MailAttachmentDownloadByteLimit/3 + MailMessageFetchByteLimit
)

var (
	errMailFolderNotFound     = errors.New("mail: folder not found")
	errMailUIDNotFound        = errors.New("mail: message uid not found")
	errMailAttachmentNotFound = errors.New("mail: attachment not found")
)

// imapClient is a minimal IMAP4rev1 client. It keeps the literal marker in the
// reconstructed response text so callers can locate a section and slice its
// payload.
type imapClient struct {
	conn net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
	tag  int
	// maxLiteral bounds any single server-declared literal. It is set per
	// operation so a hostile or broken server cannot force a large
	// allocation before the operation's budget applies.
	maxLiteral int
}

type imapResponse struct {
	tagged string
	lines  []string
}

func (p *imapSMTPProtocol) dialIMAP(ctx context.Context, credential MailCredential) (*imapClient, error) {
	host := credential.IMAPHost
	if host == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mail Connection needs imapHost.")
	}
	port := MailIMAPPort
	if p.imapPort > 0 {
		port = p.imapPort
	}
	conn, reader, err := p.dialTLS(ctx, host, port)
	if err != nil {
		return nil, err
	}
	client := &imapClient{conn: conn, r: reader, w: bufio.NewWriter(conn), maxLiteral: MailMessageFetchByteLimit}
	if err := client.greeting(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if _, err := client.command("LOGIN %s %s", imapQuoted(credential.Email), imapQuoted(credential.AuthorizationCode)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("imap login: %w", err)
	}

	return client, nil
}

func (p *imapSMTPProtocol) ValidateIMAP(ctx context.Context, credential MailCredential) error {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return err
	}

	return client.Close()
}

func (p *imapSMTPProtocol) ValidateSMTP(ctx context.Context, credential MailCredential) error {
	client, err := p.dialSMTP(ctx, credential)
	if err != nil {
		return err
	}

	return client.Close()
}

func (c *imapClient) greeting() error {
	line, err := c.readLine()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "* OK") && !strings.HasPrefix(line, "* PREAUTH") {
		return fmt.Errorf("imap: unexpected greeting: %s", line)
	}

	return nil
}

func (c *imapClient) nextTag() string {
	c.tag++
	return fmt.Sprintf("a%d", c.tag)
}

// readLine reads one response line, inlining literal payloads as
// `{n}\r\n<payload>\r\n<rest>`.
func (c *imapClient) readLine() (string, error) {
	var b strings.Builder
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return "", err
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		b.WriteString(line)
		size, ok := imapLiteralSize(line)
		if !ok {
			return b.String(), nil
		}
		if c.maxLiteral > 0 && size > c.maxLiteral {
			return "", fmt.Errorf("imap: literal of %d bytes exceeds the %d byte limit", size, c.maxLiteral)
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(c.r, payload); err != nil {
			return "", err
		}
		b.WriteString("\r\n")
		b.Write(payload)
		b.WriteString("\r\n")
	}
}

func imapLiteralSize(line string) (int, bool) {
	if !strings.HasSuffix(line, "}") {
		return 0, false
	}
	open := strings.LastIndex(line, "{")
	if open < 0 {
		return 0, false
	}
	value := strings.TrimSuffix(strings.TrimSuffix(line[open+1:], "}"), "+")
	size, err := strconv.Atoi(value)
	if err != nil || size < 0 {
		return 0, false
	}

	return size, true
}

// command sends a tagged command and collects untagged responses until the
// tagged completion. NO and BAD are returned as errors alongside the response.
func (c *imapClient) command(format string, args ...any) (*imapResponse, error) {
	tag := c.nextTag()
	if _, err := fmt.Fprintf(c.w, tag+" "+format+"\r\n", args...); err != nil {
		return nil, err
	}
	if err := c.w.Flush(); err != nil {
		return nil, err
	}
	response := &imapResponse{}
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(line, tag+" ") {
			response.tagged = line
			if imapTaggedStatus(line) != "OK" {
				return response, fmt.Errorf("imap: %s", line)
			}

			return response, nil
		}
		if strings.HasPrefix(line, "* BYE") {
			return response, fmt.Errorf("imap: server closed: %s", line)
		}
		response.lines = append(response.lines, line)
	}
}

func imapTaggedStatus(line string) string {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return ""
	}

	return strings.ToUpper(fields[1])
}

func (c *imapClient) selectMailbox(folder string, readOnly bool) error {
	verb := "SELECT"
	if readOnly {
		verb = "EXAMINE"
	}
	response, err := c.command("%s %s", verb, imapQuoted(folder))
	if err != nil {
		if response != nil && imapTaggedStatus(response.tagged) == "NO" {
			return errMailFolderNotFound
		}

		return err
	}

	return nil
}

func (c *imapClient) Close() error {
	_, _ = c.command("LOGOUT")

	return c.conn.Close()
}

func (p *imapSMTPProtocol) ListFolders(ctx context.Context, credential MailCredential) ([]MailFolder, error) {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	response, err := client.command(`LIST "" "*"`)
	if err != nil {
		return nil, err
	}
	folders := make([]MailFolder, 0, len(response.lines))
	for _, line := range response.lines {
		if folder, ok := parseIMAPListLine(line); ok {
			folders = append(folders, folder)
		}
	}

	return folders, nil
}

func (p *imapSMTPProtocol) SearchEmails(ctx context.Context, credential MailCredential, in MailSearchInput) (MailSearchResult, error) {
	folder := in.Folder
	if folder == "" {
		folder = MailDefaultFolder
	}
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return MailSearchResult{}, err
	}
	defer client.Close()
	if err := client.selectMailbox(folder, true); err != nil {
		return MailSearchResult{}, err
	}
	criteria, err := imapSearchCriteria(in)
	if err != nil {
		return MailSearchResult{}, err
	}
	response, err := client.command("UID SEARCH %s", criteria)
	if err != nil {
		return MailSearchResult{}, err
	}
	uids := parseIMAPSearchUids(response.lines)
	sort.Sort(sort.Reverse(sort.IntSlice(uids)))
	if in.BeforeUID > 0 {
		filtered := uids[:0]
		for _, uid := range uids {
			if uid < in.BeforeUID {
				filtered = append(filtered, uid)
			}
		}
		uids = filtered
	}
	limit := in.Limit
	if limit <= 0 {
		limit = MailDefaultSearchLimit
	}
	page := uids
	var next *int
	if len(page) > limit {
		page = page[:limit]
		cursor := page[len(page)-1]
		next = &cursor
	}
	summaries, err := client.fetchSummaries(page)
	if err != nil {
		return MailSearchResult{}, err
	}

	return MailSearchResult{Folder: folder, Emails: summaries, NextBeforeUID: next}, nil
}

func imapSearchCriteria(in MailSearchInput) (string, error) {
	criteria := make([]string, 0, 8)
	if in.Unseen != nil && *in.Unseen {
		criteria = append(criteria, "UNSEEN")
	}
	if in.From != "" {
		criteria = append(criteria, "FROM "+imapQuoted(in.From))
	}
	if in.To != "" {
		criteria = append(criteria, "TO "+imapQuoted(in.To))
	}
	if in.Subject != "" {
		criteria = append(criteria, "SUBJECT "+imapQuoted(in.Subject))
	}
	if in.Text != "" {
		criteria = append(criteria, "BODY "+imapQuoted(in.Text))
	}
	for _, date := range []struct{ key, value string }{{"SINCE", in.Since}, {"BEFORE", in.Before}} {
		if date.value == "" {
			continue
		}
		parsed, err := time.Parse("2006-01-02", date.value)
		if err != nil {
			return "", fmt.Errorf("mail: invalid %s date %q", strings.ToLower(date.key), date.value)
		}
		criteria = append(criteria, date.key+" "+parsed.Format("02-Jan-2006"))
	}
	if len(criteria) == 0 {
		return "ALL", nil
	}

	return strings.Join(criteria, " "), nil
}

func parseIMAPSearchUids(lines []string) []int {
	uids := make([]int, 0)
	for _, line := range lines {
		if !strings.HasPrefix(line, "* SEARCH") {
			continue
		}
		for _, field := range strings.Fields(strings.TrimPrefix(line, "* SEARCH")) {
			uid, err := strconv.Atoi(field)
			if err == nil && uid > 0 {
				uids = append(uids, uid)
			}
		}
	}

	return uids
}

func (c *imapClient) fetchSummaries(uids []int) ([]MailMessageSummary, error) {
	summaries := make([]MailMessageSummary, 0, len(uids))
	if len(uids) == 0 {
		return summaries, nil
	}
	set := make([]string, len(uids))
	for i, uid := range uids {
		set[i] = strconv.Itoa(uid)
	}
	response, err := c.command("UID FETCH %s (UID FLAGS RFC822.SIZE BODY.PEEK[HEADER.FIELDS (MESSAGE-ID SUBJECT FROM TO DATE)] BODYSTRUCTURE)", strings.Join(set, ","))
	if err != nil {
		return nil, err
	}
	byUID := make(map[int]MailMessageSummary, len(uids))
	for _, line := range response.lines {
		if !strings.Contains(line, " FETCH ") {
			continue
		}
		uid := imapFetchNumber(line, "UID")
		if uid <= 0 {
			continue
		}
		summary := MailMessageSummary{
			UID:            uid,
			To:             []MailAddress{},
			Flags:          imapFetchFlags(line),
			Size:           imapFetchNumber(line, "RFC822.SIZE"),
			HasAttachments: imapStructureHasAttachment(line),
		}
		summary.Seen = mailHasFlag(summary.Flags, `\Seen`)
		if header := imapFetchLiteral(line, "BODY[HEADER"); header != nil {
			summary = applyMailHeader(summary, header)
		}
		byUID[uid] = summary
	}
	for _, uid := range uids {
		if summary, ok := byUID[uid]; ok {
			summaries = append(summaries, summary)
		}
	}

	return summaries, nil
}

func imapFetchNumber(line, key string) int {
	index := strings.Index(line, key+" ")
	if index < 0 {
		return 0
	}
	rest := line[index+len(key)+1:]
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	value, _ := strconv.Atoi(rest[:end])

	return value
}

func imapFetchFlags(line string) []string {
	index := strings.Index(line, "FLAGS (")
	if index < 0 {
		return []string{}
	}
	rest := line[index+len("FLAGS ("):]
	end := strings.Index(rest, ")")
	if end < 0 {
		return []string{}
	}

	return strings.Fields(rest[:end])
}

func mailHasFlag(flags []string, flag string) bool {
	for _, value := range flags {
		if strings.EqualFold(value, flag) {
			return true
		}
	}

	return false
}

// imapFetchLiteral returns the payload that follows a section marker such as
// BODY[] or BODY[2.MIME].
func imapFetchLiteral(line, section string) []byte {
	index := strings.Index(line, section)
	if index < 0 {
		return nil
	}
	rest := line[index:]
	open := strings.Index(rest, "{")
	if open < 0 {
		return nil
	}
	close := strings.Index(rest[open:], "}")
	if close < 0 {
		return nil
	}
	size, err := strconv.Atoi(strings.TrimSuffix(rest[open+1:open+close], "+"))
	if err != nil || size < 0 {
		return nil
	}
	start := open + close + 1
	if strings.HasPrefix(rest[start:], "\r\n") {
		start += 2
	}
	if start+size > len(rest) {
		return nil
	}

	return []byte(rest[start : start+size])
}

func parseMailHeader(raw []byte) mail.Header {
	reader := textproto.NewReader(bufio.NewReader(bytes.NewReader(raw)))
	header, err := reader.ReadMIMEHeader()
	if err != nil && len(header) == 0 {
		return mail.Header{}
	}

	return mail.Header(header)
}

func applyMailHeader(summary MailMessageSummary, raw []byte) MailMessageSummary {
	header := parseMailHeader(raw)
	summary.MessageID = strings.TrimSpace(header.Get("Message-ID"))
	summary.Subject = decodeMailWord(header.Get("Subject"))
	summary.From = mailFirstAddress(header, "From")
	summary.To = mailHeaderAddresses(header, "To")
	if date, err := header.Date(); err == nil {
		summary.Date = &date
	}

	return summary
}

func mailFirstAddress(header mail.Header, key string) *MailAddress {
	addresses := mailHeaderAddresses(header, key)
	if len(addresses) == 0 {
		return nil
	}

	return &addresses[0]
}

func mailHeaderAddresses(header mail.Header, key string) []MailAddress {
	addresses := make([]MailAddress, 0)
	for _, value := range header[textproto.CanonicalMIMEHeaderKey(key)] {
		list, err := mail.ParseAddressList(value)
		if err != nil {
			if address, singleErr := mail.ParseAddress(value); singleErr == nil {
				list = []*mail.Address{address}
			}
		}
		for _, address := range list {
			addresses = append(addresses, MailAddress{Name: decodeMailWord(address.Name), Email: address.Address})
		}
	}

	return addresses
}

func decodeMailWord(value string) string {
	decoded, err := new(mime.WordDecoder).DecodeHeader(value)
	if err != nil {
		return value
	}

	return decoded
}

// imapStructureHasAttachment walks the BODYSTRUCTURE value for an attachment
// disposition or a filename/name parameter.
func imapStructureHasAttachment(line string) bool {
	index := strings.Index(line, "BODYSTRUCTURE ")
	if index < 0 {
		return false
	}
	rest := line[index+len("BODYSTRUCTURE "):]
	depth, end := 0, -1
scan:
	for i := range len(rest) {
		switch rest[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i + 1
				break scan
			}
		}
	}
	if end < 0 {
		return false
	}
	value, _ := parseIMAPValue(rest[:end], 0)

	return mailStructureHasAttachment(value)
}

func parseIMAPValue(s string, pos int) (any, int) {
	for pos < len(s) && s[pos] == ' ' {
		pos++
	}
	if pos >= len(s) {
		return nil, pos
	}
	switch s[pos] {
	case '(':
		pos++
		items := make([]any, 0, 4)
		for {
			for pos < len(s) && s[pos] == ' ' {
				pos++
			}
			if pos >= len(s) {
				return items, pos
			}
			if s[pos] == ')' {
				return items, pos + 1
			}
			value, next := parseIMAPValue(s, pos)
			items = append(items, value)
			pos = next
		}
	case '"':
		pos++
		var b strings.Builder
		for pos < len(s) {
			if s[pos] == '\\' && pos+1 < len(s) {
				b.WriteByte(s[pos+1])
				pos += 2
				continue
			}
			if s[pos] == '"' {
				return b.String(), pos + 1
			}
			b.WriteByte(s[pos])
			pos++
		}

		return b.String(), pos
	default:
		start := pos
		for pos < len(s) && s[pos] != ' ' && s[pos] != ')' {
			pos++
		}

		return s[start:pos], pos
	}
}

func mailStructureHasAttachment(value any) bool {
	items, ok := value.([]any)
	if !ok {
		return false
	}
	for _, item := range items {
		list, ok := item.([]any)
		if !ok {
			continue
		}
		if len(list) > 0 {
			if disposition, ok := list[0].(string); ok && strings.EqualFold(disposition, "attachment") {
				return true
			}
		}
		for i := 0; i+1 < len(list); i += 2 {
			if key, ok := list[i].(string); ok && (strings.EqualFold(key, "filename") || strings.EqualFold(key, "name")) {
				return true
			}
		}
		if mailStructureHasAttachment(list) {
			return true
		}
	}

	return false
}

func (p *imapSMTPProtocol) FetchMessage(ctx context.Context, credential MailCredential, ref MailMessageRef, maxBytes int) (MailFetchedMessage, error) {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return MailFetchedMessage{}, err
	}
	defer client.Close()
	if err := client.selectMailbox(ref.Folder, true); err != nil {
		return MailFetchedMessage{}, err
	}
	message, err := client.fetchMessage(ref.UID, maxBytes)
	if err != nil {
		return MailFetchedMessage{}, err
	}
	message.Folder = ref.Folder
	message.UID = ref.UID

	return message, nil
}

func (c *imapClient) fetchMessage(uid, maxBytes int) (MailFetchedMessage, error) {
	if maxBytes <= 0 {
		maxBytes = MailMessageFetchByteLimit
	}
	c.maxLiteral = maxBytes
	response, err := c.command("UID FETCH %d (UID FLAGS RFC822.SIZE BODY.PEEK[])", uid)
	if err != nil {
		return MailFetchedMessage{}, err
	}
	for _, line := range response.lines {
		if imapFetchNumber(line, "UID") != uid {
			continue
		}
		raw := imapFetchLiteral(line, "BODY[]")
		if raw == nil {
			continue
		}
		message, err := parseMailMessage(raw, maxBytes)
		if err != nil {
			return MailFetchedMessage{}, err
		}
		message.Flags = imapFetchFlags(line)
		message.Seen = mailHasFlag(message.Flags, `\Seen`)

		return message, nil
	}

	return MailFetchedMessage{}, errMailUIDNotFound
}

func parseMailMessage(raw []byte, maxBytes int) (MailFetchedMessage, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return MailFetchedMessage{}, fmt.Errorf("mail: parse message: %w", err)
	}
	header := msg.Header
	message := MailFetchedMessage{
		MailMessage: MailMessage{
			MessageID:   strings.TrimSpace(header.Get("Message-ID")),
			Subject:     decodeMailWord(header.Get("Subject")),
			From:        mailFirstAddress(header, "From"),
			To:          mailHeaderAddresses(header, "To"),
			Cc:          mailHeaderAddresses(header, "Cc"),
			Flags:       []string{},
			Attachments: []MailAttachmentMeta{},
		},
		InReplyTo:  strings.TrimSpace(header.Get("In-Reply-To")),
		References: mailReferences(header.Get("References"), header.Get("In-Reply-To")),
		ReplyTo:    mailHeaderAddresses(header, "Reply-To"),
	}
	if date, err := header.Date(); err == nil {
		message.Date = &date
	}
	if maxBytes <= 0 {
		maxBytes = MailMessageFetchByteLimit
	}
	topLevelID := ""
	if mediaType, _ := parseMailContentType(header.Get("Content-Type")); !strings.HasPrefix(mediaType, "multipart/") {
		// IMAP numbers the sole part of a non-multipart message 1.
		topLevelID = "1"
	}
	walk := &mailWalk{remaining: maxBytes}
	if err := walk.walk(textproto.MIMEHeader(header), msg.Body, topLevelID); err != nil {
		return MailFetchedMessage{}, err
	}
	message.Text = walk.text.String()
	message.Html = walk.html.String()
	message.Truncated = walk.truncated
	message.Attachments = walk.attachments
	if message.Attachments == nil {
		message.Attachments = []MailAttachmentMeta{}
	}

	return message, nil
}

func mailReferences(references, inReplyTo string) []string {
	chain := strings.Fields(strings.ReplaceAll(references, ",", " "))
	if len(chain) == 0 && strings.TrimSpace(inReplyTo) != "" {
		chain = strings.Fields(inReplyTo)
	}

	return chain
}

type mailWalk struct {
	text        strings.Builder
	html        strings.Builder
	attachments []MailAttachmentMeta
	truncated   bool
	remaining   int
}

func (w *mailWalk) walk(header textproto.MIMEHeader, body io.Reader, id string) error {
	mediaType, params := parseMailContentType(header.Get("Content-Type"))
	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return nil
		}
		reader := multipart.NewReader(body, boundary)
		for index := 1; ; index++ {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			child := strconv.Itoa(index)
			if id != "" {
				child = id + "." + child
			}
			if err := w.walk(part.Header, part, child); err != nil {
				return err
			}
		}
	}
	decoded := decodeMailTransfer(header.Get("Content-Transfer-Encoding"), body)
	disposition, dispositionParams := parseMailDisposition(header.Get("Content-Disposition"))
	filename := dispositionParams["filename"]
	if filename == "" {
		filename = params["name"]
	}
	filename = decodeMailWord(filename)
	contentID := strings.Trim(header.Get("Content-ID"), "<> ")
	attachment := strings.EqualFold(disposition, "attachment") || filename != "" ||
		(!strings.HasPrefix(mediaType, "text/") && contentID != "")
	if attachment {
		// Metadata only: the part body is discarded by NextPart, and its size
		// is unavailable without BODYSTRUCTURE.
		w.attachments = append(w.attachments, MailAttachmentMeta{
			AttachmentID: id, Filename: filename, ContentType: mediaType, ContentID: contentID,
		})

		return nil
	}
	switch {
	case strings.HasPrefix(mediaType, "text/plain"):
		return w.readInto(decoded, &w.text)
	case strings.HasPrefix(mediaType, "text/html"):
		return w.readInto(decoded, &w.html)
	default:
		w.attachments = append(w.attachments, MailAttachmentMeta{AttachmentID: id, ContentType: mediaType, ContentID: contentID})

		return nil
	}
}

func (w *mailWalk) readInto(reader io.Reader, dst *strings.Builder) error {
	if w.remaining <= 0 {
		w.truncated = true

		return nil
	}
	data, err := io.ReadAll(io.LimitReader(reader, int64(w.remaining)+1))
	if err != nil {
		return err
	}
	if len(data) > w.remaining {
		data = data[:w.remaining]
		w.truncated = true
	}
	w.remaining -= len(data)
	dst.Write(data)

	return nil
}

func parseMailContentType(value string) (string, map[string]string) {
	if strings.TrimSpace(value) == "" {
		return "text/plain", map[string]string{}
	}
	mediaType, params, err := mime.ParseMediaType(value)
	if err != nil {
		return "text/plain", map[string]string{}
	}

	return strings.ToLower(mediaType), params
}

func parseMailDisposition(value string) (string, map[string]string) {
	if strings.TrimSpace(value) == "" {
		return "", map[string]string{}
	}
	disposition, params, err := mime.ParseMediaType(value)
	if err != nil {
		return "", map[string]string{}
	}

	return strings.ToLower(disposition), params
}

func decodeMailTransfer(encoding string, reader io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, reader)
	case "quoted-printable":
		return quotedprintable.NewReader(reader)
	default:
		return reader
	}
}

func (p *imapSMTPProtocol) DownloadAttachment(ctx context.Context, credential MailCredential, ref MailMessageRef, attachmentID string) (MailAttachmentContent, error) {
	if !mailValidPartID(attachmentID) {
		return MailAttachmentContent{}, contract.Errorf(contract.ErrInvalidInput, "attachmentId is not a valid body part id.")
	}
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return MailAttachmentContent{}, err
	}
	defer client.Close()
	if err := client.selectMailbox(ref.Folder, true); err != nil {
		return MailAttachmentContent{}, err
	}
	client.maxLiteral = MailAttachmentWireByteLimit
	response, err := client.command("UID FETCH %d (UID BODY.PEEK[%s.MIME] BODY.PEEK[%s])", ref.UID, attachmentID, attachmentID)
	if err != nil {
		return MailAttachmentContent{}, err
	}
	for _, line := range response.lines {
		if imapFetchNumber(line, "UID") != ref.UID {
			continue
		}
		header := imapFetchLiteral(line, "BODY["+attachmentID+".MIME]")
		body := imapFetchLiteral(line, "BODY["+attachmentID+"]")
		if header == nil || body == nil {
			continue
		}

		return parseMailAttachmentParts(attachmentID, header, body)
	}

	return MailAttachmentContent{}, errMailAttachmentNotFound
}

func mailValidPartID(id string) bool {
	if id == "" {
		return false
	}
	for _, segment := range strings.Split(id, ".") {
		value, err := strconv.Atoi(segment)
		if err != nil || value < 1 {
			return false
		}
	}

	return true
}

// parseMailAttachmentParts decodes one attachment from its MIME header and raw
// part body.
func parseMailAttachmentParts(id string, header, body []byte) (MailAttachmentContent, error) {
	h := parseMailHeader(header)
	mediaType, params := parseMailContentType(h.Get("Content-Type"))
	_, dispositionParams := parseMailDisposition(h.Get("Content-Disposition"))
	filename := dispositionParams["filename"]
	if filename == "" {
		filename = params["name"]
	}
	decoded := decodeMailTransfer(h.Get("Content-Transfer-Encoding"), bytes.NewReader(body))
	data, err := io.ReadAll(io.LimitReader(decoded, int64(MailAttachmentDownloadByteLimit)+1))
	if err != nil {
		return MailAttachmentContent{}, err
	}
	if len(data) > MailAttachmentDownloadByteLimit {
		return MailAttachmentContent{}, contract.Errorf(contract.ErrFileTooLarge, "Mail attachment exceeds %d bytes.", MailAttachmentDownloadByteLimit)
	}

	return MailAttachmentContent{AttachmentID: id, Filename: decodeMailWord(filename), ContentType: mediaType, Body: data}, nil
}

func (c *imapClient) requireUID(uid int) error {
	response, err := c.command("UID SEARCH UID %d", uid)
	if err != nil {
		return err
	}
	if len(parseIMAPSearchUids(response.lines)) == 0 {
		return errMailUIDNotFound
	}

	return nil
}

func (p *imapSMTPProtocol) SetSeen(ctx context.Context, credential MailCredential, ref MailMessageRef, seen bool) error {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.selectMailbox(ref.Folder, false); err != nil {
		return err
	}
	if err := client.requireUID(ref.UID); err != nil {
		return err
	}
	op := "+FLAGS"
	if !seen {
		op = "-FLAGS"
	}
	_, err = client.command("UID STORE %d %s.SILENT (\\Seen)", ref.UID, op)

	return err
}

func (p *imapSMTPProtocol) MoveEmail(ctx context.Context, credential MailCredential, ref MailMessageRef, targetFolder string) error {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.selectMailbox(ref.Folder, false); err != nil {
		return err
	}
	if err := client.requireUID(ref.UID); err != nil {
		return err
	}
	response, err := client.command("UID MOVE %d %s", ref.UID, imapQuoted(targetFolder))
	if err == nil {
		return nil
	}
	if response == nil || imapTaggedStatus(response.tagged) != "BAD" {
		if response != nil && imapTaggedStatus(response.tagged) == "NO" {
			return errMailFolderNotFound
		}

		return err
	}
	// Servers without MOVE (RFC 6851) get the portable copy-delete path.
	if _, err := client.command("UID COPY %d %s", ref.UID, imapQuoted(targetFolder)); err != nil {
		return err
	}
	if _, err := client.command(`UID STORE %d +FLAGS.SILENT (\Deleted)`, ref.UID); err != nil {
		return err
	}
	if _, err := client.command("UID EXPUNGE %d", ref.UID); err != nil {
		_, err = client.command("EXPUNGE")

		return err
	}

	return nil
}

func (p *imapSMTPProtocol) DeleteEmail(ctx context.Context, credential MailCredential, ref MailMessageRef) error {
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.selectMailbox(ref.Folder, false); err != nil {
		return err
	}
	if err := client.requireUID(ref.UID); err != nil {
		return err
	}
	if _, err := client.command(`UID STORE %d +FLAGS.SILENT (\Deleted)`, ref.UID); err != nil {
		return err
	}
	if _, err := client.command("UID EXPUNGE %d", ref.UID); err != nil {
		_, err = client.command("EXPUNGE")

		return err
	}

	return nil
}

func (p *imapSMTPProtocol) FolderStatus(ctx context.Context, credential MailCredential, folder string) (MailFolderStatus, error) {
	if folder == "" {
		folder = MailDefaultFolder
	}
	client, err := p.dialIMAP(ctx, credential)
	if err != nil {
		return MailFolderStatus{}, err
	}
	defer client.Close()
	response, err := client.command("STATUS %s (MESSAGES RECENT UNSEEN UIDNEXT UIDVALIDITY)", imapQuoted(folder))
	if err != nil {
		if response != nil && imapTaggedStatus(response.tagged) == "NO" {
			return MailFolderStatus{}, errMailFolderNotFound
		}

		return MailFolderStatus{}, err
	}
	for _, line := range response.lines {
		if strings.HasPrefix(line, "* STATUS") {
			return parseIMAPStatus(folder, line), nil
		}
	}

	return MailFolderStatus{Folder: folder}, nil
}

func parseIMAPStatus(folder, line string) MailFolderStatus {
	status := MailFolderStatus{Folder: folder}
	// The folder name may itself contain parentheses (quoted), and STATUS
	// values are numeric, so the field list starts at the last "(".
	open := strings.LastIndex(line, "(")
	close := strings.LastIndex(line, ")")
	if open < 0 || close <= open {
		return status
	}
	fields := strings.Fields(line[open+1 : close])
	for i := 0; i+1 < len(fields); i += 2 {
		value := fields[i+1]
		switch strings.ToUpper(fields[i]) {
		case "MESSAGES":
			status.Messages = mailIntPointer(value)
		case "RECENT":
			status.Recent = mailIntPointer(value)
		case "UNSEEN":
			status.Unseen = mailIntPointer(value)
		case "UIDNEXT":
			status.UIDNext = mailIntPointer(value)
		case "UIDVALIDITY":
			uidValidity := strings.Trim(value, `"`)
			status.UIDValidity = &uidValidity
		}
	}

	return status
}

func mailIntPointer(value string) *int {
	parsed, err := strconv.Atoi(strings.Trim(value, `"`))
	if err != nil {
		return nil
	}

	return &parsed
}
