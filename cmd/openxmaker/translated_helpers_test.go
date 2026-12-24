package main

func translatedMongooseTable(rows string) string {
	return `<!DOCTYPE html><html><body><table><tbody id="tb">` + rows + `</tbody></table><address>Mongoose v.7.11</address></body></html>`
}
